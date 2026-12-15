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
	sessionAuthAtKey       = "auth_at_us"   // unix time (µs) the session was opened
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

// dummyHash makes a login with an unknown email cost the same time as one
// with a wrong password (no account enumeration through timing).
var dummyHash, _ = argon2id.CreateHash("not-a-real-password", argon2id.DefaultParams)

// CheckPassword returns the user if the password matches.
func (s *Service) CheckPassword(ctx context.Context, email, pw string) (*store.User, error) {
	if len(pw) > MaxPassword {
		return nil, ErrBadCredentials
	}
	u, err := s.store.UserByEmail(ctx, email)
	if err != nil || u.PasswordHash == nil {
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

// NewMagicToken issues a single-use login link token.
func (s *Service) NewMagicToken(ctx context.Context, userID string) (string, error) {
	t := RandomToken()
	return t, s.store.CreateLoginToken(ctx, userID, "magic", t, magicTTL)
}

func (s *Service) NewVerifyToken(ctx context.Context, userID string) (string, error) {
	t := RandomToken()
	return t, s.store.CreateLoginToken(ctx, userID, "verify", t, verifyTTL)
}

// Login starts an authenticated session (new token) and attaches the
// browser's anonymous scans to the account.
func (s *Service) Login(ctx context.Context, r *http.Request, userID string) error {
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionUserKey, userID)
	s.Sessions.Put(ctx, sessionAuthAtKey, time.Now().UnixMicro())
	s.Sessions.Remove(ctx, sessionImpersonatorKey)
	return s.store.ClaimScans(ctx, userID, ClaimHash(r))
}

// Refresh marks the current session as opened after revokedAt, so that it
// survives the revocation of the account's other sessions done just before
// (the database's clock, not this host's, decides).
func (s *Service) Refresh(ctx context.Context, revokedAt time.Time) error {
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionAuthAtKey, max(time.Now().UnixMicro(), revokedAt.UnixMicro()+1))
	return nil
}

// Impersonate makes the admin's session act as another account ("log in as"),
// without claiming the browser's anonymous scans. StopImpersonating goes back.
func (s *Service) Impersonate(ctx context.Context, adminID, userID string) error {
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessionUserKey, userID)
	s.Sessions.Put(ctx, sessionImpersonatorKey, adminID)
	s.Sessions.Put(ctx, sessionAuthAtKey, time.Now().UnixMicro())
	return nil
}

// Impersonator is the admin acting as the current user, or "".
func (s *Service) Impersonator(ctx context.Context) string {
	return s.Sessions.GetString(ctx, sessionImpersonatorKey)
}

// StopImpersonating returns the session to the admin; it returns the admin id
// and the account that was impersonated.
func (s *Service) StopImpersonating(ctx context.Context) (adminID, userID string, err error) {
	adminID, userID = s.Impersonator(ctx), s.UserID(ctx)
	if adminID == "" {
		return "", "", errors.New("not impersonating")
	}
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return "", "", err
	}
	s.Sessions.Put(ctx, sessionUserKey, adminID)
	s.Sessions.Remove(ctx, sessionImpersonatorKey)
	s.Sessions.Put(ctx, sessionAuthAtKey, time.Now().UnixMicro())
	return adminID, userID, nil
}

type ctxKey struct{}

// Validate checks the session's account on every request: a deleted account,
// or sessions revoked after this one was opened, log the browser out. The
// user is kept in the request context for CurrentUser.
func (s *Service) Validate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := s.UserID(ctx)
		if id == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, err := s.store.UserByID(ctx, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && u.SessionsRevokedAt != nil &&
			s.Sessions.GetInt64(ctx, sessionAuthAtKey) <= u.SessionsRevokedAt.UnixMicro()) {
			s.Sessions.Remove(ctx, sessionUserKey)
			s.Sessions.Remove(ctx, sessionImpersonatorKey)
			next.ServeHTTP(w, r)
			return
		}
		if err == nil {
			r = r.WithContext(context.WithValue(ctx, ctxKey{}, u))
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

// CurrentUser returns the logged-in user, or nil.
func (s *Service) CurrentUser(ctx context.Context) *store.User {
	if u, ok := ctx.Value(ctxKey{}).(*store.User); ok && u.ID == s.UserID(ctx) {
		return u
	}
	id := s.UserID(ctx)
	if id == "" {
		return nil
	}
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return nil
	}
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
