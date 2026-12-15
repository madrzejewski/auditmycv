package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"atscan/internal/auth"
	"atscan/internal/httpx"
	"atscan/internal/store"
)

type userView struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Verified    bool   `json:"verified"`
	HasPassword bool   `json:"has_password"`
	Admin       bool   `json:"admin"`
}

func viewUser(u *store.User) *userView {
	return &userView{ID: u.ID, Email: u.Email, Verified: u.Verified(), HasPassword: u.PasswordHash != nil, Admin: u.IsAdmin}
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	// Revalidated on every load: features (AI, antivirus) change with the config.
	w.Header().Set("Cache-Control", "no-cache")
	httpx.JSON(w, http.StatusOK, map[string]any{
		"limits": map[string]any{
			"max_upload_bytes": s.cfg.Limits.MaxUploadBytes,
			"max_pages":        s.cfg.Limits.MaxPages,
			"max_chars":        s.cfg.Limits.MaxChars,
			"max_job_chars":    s.cfg.Limits.MaxJobChars,
			"retention_days":   int(s.cfg.Limits.Retention.Hours() / 24),
		},
		"features": map[string]bool{"ai": s.cfg.AIEnabled(), "antivirus": s.cfg.AntivirusRequired},
	})
}

// handleMe tells the frontend who is there, the daily limits and today's usage.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := s.auth.CurrentUser(r.Context())
	usage, err := s.store.QuotaUsage(r.Context(), s.subject(r, u))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	var uv *userView
	if u != nil {
		uv = viewUser(u)
	}
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]any{"user": uv, "limits": dailyLimits(u), "usage": usage, "unlimited": s.unlimited(u)}
	if claim := auth.ClaimHash(r); u != nil && u.Verified() && claim != nil && s.auth.Impersonator(r.Context()) == "" {
		available, err := s.store.HasClaimableScans(r.Context(), claim)
		if err != nil {
			internalError(w)
			return
		}
		out["can_import"] = available
	}
	if id := s.auth.Impersonator(r.Context()); id != "" {
		if a, err := s.store.UserByID(r.Context(), id); err == nil {
			out["impersonator"] = a.Email
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// The signup alias accepts the legacy optional password field. A password is
// established only by the verified owner on the account page.
func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	s.handleMagicRequest(w, r)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.checkCaptcha(w, r) {
		return
	}
	var in credentials
	if !httpx.Decode(w, r, 4<<10, &in) {
		return
	}
	email, err := auth.NormalizeEmail(in.Email)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "bad_credentials", "Wrong email or password.")
		return
	}
	// Only failures consume the account's budget, but a locked account is
	// refused before the password is even checked.
	if !s.limitAccount.Peek("login:" + email) {
		s.audit(r, "login_locked", "", "", map[string]any{"email": email})
		httpx.Error(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts on this account, try again in a few minutes.")
		return
	}
	u, err := s.auth.CheckPassword(r.Context(), email, in.Password)
	if err != nil {
		s.limitAccount.Allow("login:" + email)
		s.audit(r, "login_failed", "", "", map[string]any{"email": email})
		httpx.Error(w, http.StatusUnauthorized, "bad_credentials", "Wrong email or password.")
		return
	}
	if err := s.auth.Login(r.Context(), u); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "login", u.ID, "", map[string]any{"method": "password"})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "logged_in", "user": viewUser(u)})
}

// handleMagicRequest sends a login link, creating the account if needed:
// "continue with email" is the whole signup. Always answers the same.
func (s *Server) handleMagicRequest(w http.ResponseWriter, r *http.Request) {
	if !s.checkCaptcha(w, r) {
		return
	}
	var in credentials
	if !httpx.Decode(w, r, 4<<10, &in) {
		return
	}
	email, err := auth.NormalizeEmail(in.Email)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_email", "Invalid email address.")
		return
	}
	ctx := r.Context()
	u, created, err := s.store.FindOrCreateUser(ctx, email)
	if err != nil {
		internalError(w)
		return
	}
	if created {
		s.audit(r, "signup", u.ID, "", map[string]any{"email": email})
	}
	token := s.auth.RequestLink(ctx)
	s.sendLink(ctx, u, siteLang(r), "magic", token)
	s.audit(r, "magic_request", u.ID, "", nil)
	httpx.JSON(w, http.StatusAccepted, map[string]any{"status": "check_email"})
}

func (s *Server) handleMagicVerify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token        string `json:"token"`
		Kind         string `json:"kind"`
		ConfirmEmail string `json:"confirm_email"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	if in.Kind == "" {
		in.Kind = "magic"
	}
	invalid := func() { httpx.Error(w, http.StatusBadRequest, "invalid_token", "Invalid or expired link.") }
	if len(in.Token) != 43 || (in.Kind != "magic" && in.Kind != "verify") {
		invalid()
		return
	}
	ctx := r.Context()
	email, err := s.store.LoginTokenRecipient(ctx, in.Kind, in.Token)
	if err != nil {
		invalid()
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if in.ConfirmEmail == "" && !s.auth.RequestedHere(ctx, in.Token) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "confirm_email", "email": email})
		return
	}
	if in.ConfirmEmail != "" && in.ConfirmEmail != email {
		invalid()
		return
	}
	u, err := s.store.ConsumeLoginToken(ctx, in.Kind, in.Token, email)
	if err != nil {
		invalid()
		return
	}
	if err := s.auth.Login(ctx, u); err != nil {
		internalError(w)
		return
	}
	s.audit(r, "login", u.ID, "", map[string]any{"method": in.Kind})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "logged_in", "user": viewUser(u)})
}

// Import requires an intentional action naming the current, verified recipient.
func (s *Server) handleClaimScans(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ConfirmEmail string `json:"confirm_email"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	if u == nil || !u.Verified() || s.auth.Impersonator(ctx) != "" || in.ConfirmEmail != u.Email {
		httpx.Error(w, http.StatusForbidden, "confirm_mismatch", "Confirm the destination email address.")
		return
	}
	count, err := s.store.ClaimScans(ctx, u, auth.ClaimHash(r))
	if err != nil {
		internalError(w)
		return
	}
	if count > 0 {
		s.audit(r, "scans_import", u.ID, "", map[string]any{"count": count})
	}
	httpx.JSON(w, http.StatusOK, map[string]int64{"imported": count})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if id := s.auth.UserID(r.Context()); id != "" {
		s.audit(r, "logout", id, "", nil)
	}
	_ = s.auth.Logout(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, 2<<10, &in) {
		return
	}
	h, err := auth.HashPassword(in.Password)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "The password must be 10 to 128 characters long.")
		return
	}
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	if u == nil || !u.Verified() {
		httpx.Error(w, http.StatusForbidden, "email_unverified", "Confirm the email address first.")
		return
	}
	u, err = s.store.SetPassword(ctx, u, h)
	if err == nil {
		err = s.auth.Refresh(ctx, u)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "password_set", s.auth.UserID(r.Context()), "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResendVerify(w http.ResponseWriter, r *http.Request) {
	if u := s.auth.CurrentUser(r.Context()); u != nil && !u.Verified() {
		s.sendVerify(r.Context(), u, siteLang(r))
	}
	w.WriteHeader(http.StatusAccepted)
}

// Login emails, in the language of the page that asked for them.
var mailTexts = map[string]struct{ linkPath, magicSubject, magicBody, verifySubject, verifyBody string }{
	"fr": {
		linkPath:      "/connexion/lien",
		magicSubject:  "Votre lien de connexion AuditMyCV",
		magicBody:     "Bonjour,\n\nVoici votre lien de connexion à AuditMyCV, valable 15 minutes et une seule fois :\n\n%s\n\nSi vous n'avez rien demandé, ignorez ce message.\n",
		verifySubject: "Confirmez votre adresse email",
		verifyBody:    "Bienvenue sur AuditMyCV !\n\nConfirmez cette adresse pour vous connecter à votre compte :\n\n%s\n",
	},
	"en": {
		linkPath:      "/en/sign-in/link",
		magicSubject:  "Your AuditMyCV sign-in link",
		magicBody:     "Hello,\n\nHere is your sign-in link to AuditMyCV, valid for 15 minutes and once only:\n\n%s\n\nIf you did not ask for it, ignore this message.\n",
		verifySubject: "Confirm your email address",
		verifyBody:    "Welcome to AuditMyCV!\n\nConfirm this address to sign in to your account:\n\n%s\n",
	},
}

// mailAllowed throttles emails to one address: a burst limit, then a daily
// budget (the signup form must not become a way to flood an inbox).
func (s *Server) mailAllowed(ctx context.Context, u *store.User) bool {
	if !s.limitMail.Allow("mail:" + strings.ToLower(u.Email)) {
		s.log.Warn("mail throttled", "user", u.ID)
		return false
	}
	_, err := s.store.TakeQuota(ctx, "mail:"+u.Email, "mail", 5)
	return err == nil
}

func (s *Server) sendMagicLink(ctx context.Context, u *store.User, lang string) {
	s.sendLink(ctx, u, lang, "magic", auth.RandomToken())
}

func (s *Server) sendVerify(ctx context.Context, u *store.User, lang string) {
	s.sendLink(ctx, u, lang, "verify", auth.RandomToken())
}

func (s *Server) sendLink(ctx context.Context, u *store.User, lang, kind, token string) {
	if !s.mailAllowed(ctx, u) {
		return
	}
	if err := s.auth.IssueLink(ctx, u, token, kind); err != nil {
		s.log.Error("issue login link", "err", err)
		return
	}
	m := mailTexts[lang]
	subject, body := m.magicSubject, m.magicBody
	if kind == "verify" {
		subject, body = m.verifySubject, m.verifyBody
	}
	s.sendAsync(u.Email, subject, fmt.Sprintf(body, s.cfg.PublicURL+m.linkPath+"?kind="+kind+"&token="+token))
}

// sendAsync sends without making the request wait (and without leaking,
// through response time, whether an account exists).
func (s *Server) sendAsync(to, subject, body string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.mail.Send(ctx, to, subject, body); err != nil {
			s.log.Error("send mail", "err", err)
		}
	}()
}
