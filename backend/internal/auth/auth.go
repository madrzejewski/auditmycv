// Package auth handles accounts and sessions, with proven libraries rather
// than home-made crypto:
//
//   - sessions: alexedwards/scs, stored server-side in PostgreSQL (pgxstore);
//     the cookie only holds a random token. HttpOnly, Secure, SameSite=Lax,
//     token renewed at login (no session fixation), revocable.
//   - passwords: argon2id (alexedwards/argon2id), optional;
//   - magic links: 32 random bytes, only their SHA-256 stored, single use,
//     15 minutes; consumed by a POST from the page, so that mail scanners
//     prefetching the link cannot burn it;
//   - CSRF: Go's http.CrossOriginProtection (Sec-Fetch-Site / Origin) on
//     every state-changing request, plus SameSite=Lax cookies.
//
// Signup is one field: an email. A password can be added, or not.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"

	"atscan/internal/store"
)

const (
	sessionUserKey         = "user_id"
	sessionVersionKey      = "user_version"
	sessionAdminVersionKey = "admin_version"
	sessionLinkKey         = "requested_link"
	sessionImpersonatorKey = "impersonator" // admin id while acting as another account
	ClaimCookie            = "atscan_claim"
	magicTTL               = 15 * time.Minute
	verifyTTL              = 48 * time.Hour
	MinPassword            = 10
	MaxPassword            = 128 // argon2 on megabytes of input is a DoS vector
)

var (
	ErrInvalidEmail   = errors.New("invalid email")
	ErrWeakPassword   = errors.New("password too short or too long")
	ErrBadCredentials = errors.New("bad credentials")
)

type Service struct {
	Sessions *scs.SessionManager
	store    *store.Store
	secure   bool
}

func New(st *store.Store, secure bool) *Service {
	sm := scs.New()
	sm.Store = pgxstore.NewWithCleanupInterval(st.Pool, 0) // housekeeping job purges
	sm.Lifetime = 30 * 24 * time.Hour
	sm.IdleTimeout = 7 * 24 * time.Hour
	sm.Cookie.Name = "atscan_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.Secure = secure
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Persist = true
	sm.Cookie.Path = "/"
	return &Service{Sessions: sm, store: st, secure: secure}
}

// strict ASCII-only address, no quotes or comments: safe everywhere it goes
// (SMTP headers, logs).
var emailPattern = regexp.MustCompile(`^[a-z0-9._%+-]{1,64}@[a-z0-9-]{1,63}(\.[a-z0-9-]{1,63})+$`)

func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 || !emailPattern.MatchString(email) {
		return "", ErrInvalidEmail
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return "", ErrInvalidEmail
	}
	return email, nil
}

func HashPassword(pw string) (string, error) {
	if len(pw) < MinPassword || len(pw) > MaxPassword {
		return "", ErrWeakPassword
	}
	return argon2id.CreateHash(pw, argon2id.DefaultParams)
}

// EnsureAdmin applies the operator's configured password. The comparison runs
// under the account lock so concurrent or repeated deployments are idempotent.
func EnsureAdmin(ctx context.Context, st *store.Store, email, password string) (bool, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	return st.UpsertAdmin(ctx, email, hash, func(existing string) bool {
		ok, err := argon2id.ComparePasswordAndHash(password, existing)
		return err == nil && ok
	})
}

// dummyHash makes a login with an unknown email cost the same time as one
// with a wrong password (no account enumeration through timing).
var dummyHash, _ = argon2id.CreateHash("not-a-real-password", argon2id.DefaultParams)

// CheckPassword returns the user if the password matches.
func (s *Service) CheckPassword(ctx context.Context, email, pw string) (*store.User, error) {
	if len(pw) > MaxPassword {
		return nil, ErrBadCredentials
	}
	u, err := s.store.UserByEmail(ctx, email)
	if err != nil || !u.Verified() || u.PasswordHash == nil {
		_, _ = argon2id.ComparePasswordAndHash(pw, dummyHash)
		return nil, ErrBadCredentials
	}
	ok, err := argon2id.ComparePasswordAndHash(pw, *u.PasswordHash)
	if err != nil || !ok {
		return nil, ErrBadCredentials
	}
	return u, nil
}

func RandomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// RequestLink binds a new login request to this browser. Another device can
// still use the link after explicitly confirming its recipient.
func (s *Service) RequestLink(ctx context.Context) string {
	token := RandomToken()
	s.Sessions.Put(ctx, sessionLinkKey, HashClaim(token))
	return token
}

func (s *Service) RequestedHere(ctx context.Context, token string) bool {
	return hmac.Equal(s.Sessions.GetBytes(ctx, sessionLinkKey), HashClaim(token))
}

func (s *Service) IssueLink(ctx context.Context, u *store.User, token, purpose string) error {
	ttl := magicTTL
	if purpose == "verify" {
		ttl = verifyTTL
	}
	return s.store.CreateLoginToken(ctx, u, purpose, token, ttl)
}

// Login records the version at credential verification. A concurrent change
// to the identity invalidates the session even if its cookie is saved later.
func (s *Service) Login(ctx context.Context, u *store.User) error {
	if !u.Verified() {
		return ErrBadCredentials
	}
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionUserKey, u.ID)
	s.Sessions.Put(ctx, sessionVersionKey, u.SessionVersion)
	s.Sessions.Remove(ctx, sessionImpersonatorKey)
	s.Sessions.Remove(ctx, sessionAdminVersionKey)
	s.Sessions.Remove(ctx, sessionLinkKey)
	return nil
}

func (s *Service) Refresh(ctx context.Context, u *store.User) error {
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionVersionKey, u.SessionVersion)
	return nil
}

func (s *Service) Impersonate(ctx context.Context, admin, target *store.User) error {
	if !admin.IsAdmin || target.IsAdmin || admin.ID != s.UserID(ctx) || s.Impersonator(ctx) != "" {
		return ErrBadCredentials
	}
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionImpersonatorKey, admin.ID)
	s.Sessions.Put(ctx, sessionAdminVersionKey, s.Sessions.GetInt64(ctx, sessionVersionKey))
	s.Sessions.Put(ctx, sessionUserKey, target.ID)
	s.Sessions.Put(ctx, sessionVersionKey, target.SessionVersion)
	s.Sessions.Remove(ctx, sessionLinkKey)
	return nil
}

func (s *Service) Impersonator(ctx context.Context) string {
	return s.Sessions.GetString(ctx, sessionImpersonatorKey)
}

// Restoration uses the original admin proof and never advances its version.
func (s *Service) StopImpersonating(ctx context.Context) (adminID, userID string, err error) {
	adminID, userID = s.Impersonator(ctx), s.UserID(ctx)
	if adminID == "" {
		return "", "", errors.New("not impersonating")
	}
	if _, err := s.sessionUser(ctx); err != nil {
		return "", "", err
	}
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return "", "", err
	}
	s.Sessions.Put(ctx, sessionUserKey, adminID)
	s.Sessions.Put(ctx, sessionVersionKey, s.Sessions.GetInt64(ctx, sessionAdminVersionKey))
	s.Sessions.Remove(ctx, sessionImpersonatorKey)
	s.Sessions.Remove(ctx, sessionAdminVersionKey)
	return adminID, userID, nil
}

type ctxKey struct{}

func (s *Service) sessionUser(ctx context.Context) (*store.User, error) {
	u, err := s.store.UserByID(ctx, s.UserID(ctx))
	if err != nil {
		return nil, err
	}
	if u.SessionVersion != s.Sessions.GetInt64(ctx, sessionVersionKey) {
		return nil, ErrBadCredentials
	}
	if id := s.Impersonator(ctx); id != "" {
		admin, err := s.store.UserByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if u.IsAdmin || !admin.IsAdmin || !admin.Verified() || admin.SessionVersion != s.Sessions.GetInt64(ctx, sessionAdminVersionKey) {
			return nil, ErrBadCredentials
		}
	} else if !u.Verified() {
		return nil, ErrBadCredentials
	}
	return u, nil
}

func (s *Service) Validate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if s.UserID(ctx) != "" {
			u, err := s.sessionUser(ctx)
			switch {
			case errors.Is(err, store.ErrNotFound), errors.Is(err, ErrBadCredentials):
				if err := s.Logout(ctx); err != nil {
					http.Error(w, "Session unavailable", http.StatusServiceUnavailable)
					return
				}
			case err != nil:
				http.Error(w, "Session unavailable", http.StatusServiceUnavailable)
				return
			default:
				r = r.WithContext(context.WithValue(ctx, ctxKey{}, u))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) Logout(ctx context.Context) error {
	return s.Sessions.Destroy(ctx)
}

func (s *Service) UserID(ctx context.Context) string {
	return s.Sessions.GetString(ctx, sessionUserKey)
}

func (s *Service) CurrentUser(ctx context.Context) *store.User {
	u, _ := ctx.Value(ctxKey{}).(*store.User)
	return u
}

// ClaimToken returns the anonymous claim token of the browser, creating it.
func (s *Service) ClaimToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(ClaimCookie); err == nil && len(c.Value) == 43 {
		return c.Value
	}
	t := RandomToken()
	http.SetCookie(w, &http.Cookie{
		Name: ClaimCookie, Value: t, Path: "/", MaxAge: 30 * 24 * 3600,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
	return t
}

// ClaimHash is the SHA-256 of the browser's claim token, or nil.
func ClaimHash(r *http.Request) []byte {
	c, err := r.Cookie(ClaimCookie)
	if err != nil || len(c.Value) != 43 {
		return nil
	}
	return HashClaim(c.Value)
}

func HashClaim(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
