// Package api is the HTTP layer: a JSON API under /api, the public share
// pages under /r (server-rendered, for search engines). The website is a
// separate static build (web/), served by Caddy in front of this API.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"atscan/internal/auth"
	"atscan/internal/captcha"
	"atscan/internal/config"
	"atscan/internal/httpx"
	"atscan/internal/mail"
	"atscan/internal/metrics"
	"atscan/internal/storage"
	"atscan/internal/store"
)

type Server struct {
	cfg   *config.Config
	store *store.Store
	files *storage.Store
	auth  *auth.Service
	queue *river.Client[pgx.Tx]
	mail  mail.Sender
	log   *slog.Logger

	limitAPI    *httpx.Limiter
	limitUpload *httpx.Limiter
	limitAuth   *httpx.Limiter
	// Per target, whatever the client IP: failed logins of one account
	// (distributed brute force) and emails sent to one address (mail bombing).
	limitAccount *httpx.Limiter
	limitMail    *httpx.Limiter
	captcha      *captcha.Issuer
	status       statusCache
}

type Deps struct {
	Cfg   *config.Config
	Store *store.Store
	Files *storage.Store
	Auth  *auth.Service
	Queue *river.Client[pgx.Tx]
	Mail  mail.Sender
	Log   *slog.Logger
}

func New(d Deps) *Server {
	// Per-IP request rates. With DISABLE_QUOTAS (local testing) they are
	// relaxed too, so that quick manual tests do not hit them.
	k := 1.0
	if d.Cfg.QuotasDisabled {
		k = 20
	}
	return &Server{
		cfg: d.Cfg, store: d.Store, files: d.Files, auth: d.Auth, queue: d.Queue,
		mail: d.Mail, log: d.Log,
		limitAPI:    httpx.NewLimiter(120*k, int(40*k)),
		limitUpload: httpx.NewLimiter(6*k, int(3*k)),
		limitAuth:   httpx.NewLimiter(10*k, int(5*k)),
		// 10 failed logins, then one every 3 minutes (a security control: not
		// relaxed by DISABLE_QUOTAS); 3 emails, then one every 5 minutes.
		limitAccount: httpx.NewLimiter(1.0/3, 10),
		limitMail:    httpx.NewLimiter(1.0/5*k, int(3*k)),
		// About half a second of work in a browser; valid 10 minutes, once.
		captcha: captcha.New(captchaKey(d.Cfg.IPHashKey), 50_000, 10*time.Minute),
	}
}

// captchaKey derives the challenges' HMAC key from a server secret.
func captchaKey(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("atscan captcha v1"))
	return m.Sum(nil)
}

// ipKey is the rate-limit key of a client: its IPv4 address, or its IPv6 /64
// (one subscriber usually holds a whole /64: per-address limits would be
// bypassed by rotating addresses).
func (s *Server) ipKey(r *http.Request) string {
	ip := httpx.ClientIP(r, s.cfg.TrustedProxies)
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// Handler builds the whole HTTP handler with its middleware chain.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	rl := func(l *httpx.Limiter, h http.Handler) http.Handler { return httpx.RateLimit(l, s.ipKey, h) }

	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /status", s.handleStatusPage)
	mux.HandleFunc("GET /status.json", s.handleStatusJSON)
	mux.HandleFunc("GET /status/{component}", s.handleStatusComponent)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.Handle("GET /api/captcha", rl(s.limitAuth, http.HandlerFunc(s.handleCaptcha)))
	mux.HandleFunc("GET /api/stats", s.handleStats)

	mux.Handle("POST /api/auth/signup", rl(s.limitAuth, http.HandlerFunc(s.handleSignup)))
	mux.Handle("POST /api/auth/login", rl(s.limitAuth, http.HandlerFunc(s.handleLogin)))
	mux.Handle("POST /api/auth/magic/request", rl(s.limitAuth, http.HandlerFunc(s.handleMagicRequest)))
	mux.Handle("POST /api/auth/magic/verify", rl(s.limitAuth, http.HandlerFunc(s.handleMagicVerify)))
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.Handle("POST /api/auth/password", rl(s.limitAuth, s.requireUser(s.handleSetPassword)))
	mux.Handle("POST /api/auth/verify/resend", rl(s.limitAuth, s.requireUser(s.handleResendVerify)))

	mux.Handle("POST /api/scans", rl(s.limitUpload, http.HandlerFunc(s.handleUpload)))
	mux.Handle("POST /api/me/scans/import", s.requireUser(s.handleClaimScans))
	mux.Handle("GET /api/scans", s.requireUser(s.handleListScans))
	mux.HandleFunc("GET /api/scans/{id}", s.handleGetScan)
	mux.HandleFunc("DELETE /api/scans/{id}", s.handleDeleteScan)
	mux.Handle("POST /api/scans/{id}/ai/cv", s.requireUser(s.handleAICV))
	mux.Handle("PUT /api/scans/{id}/job", s.requireUser(s.handleJob))
	mux.Handle("PUT /api/scans/{id}/keep", s.requireUser(s.handleKeep))
	mux.Handle("POST /api/scans/{id}/share", s.requireUser(s.handleShare))
	mux.Handle("DELETE /api/scans/{id}/share", s.requireUser(s.handleUnshare))

	mux.Handle("POST /api/scans/{id}/refresh", s.requireUser(s.handleRefresh))
	mux.Handle("PUT /api/scans/{id}/project", s.requireUser(s.handleMoveScan))
	mux.HandleFunc("PUT /api/scans/{id}/family", s.handleSetFamily)
	mux.HandleFunc("GET /api/engines", s.handleEngines)
	mux.Handle("GET /api/projects", s.requireUser(s.handleListProjects))
	mux.Handle("POST /api/projects", s.requireUser(s.handleCreateProject))
	mux.Handle("PATCH /api/projects/{id}", s.requireUser(s.handleRenameProject))
	mux.Handle("DELETE /api/projects/{id}", s.requireUser(s.handleDeleteProject))
	mux.Handle("GET /api/projects/{id}/timeline", s.requireUser(s.handleTimeline))
	mux.Handle("POST /api/projects/{id}/refresh", s.requireUser(s.handleProjectRefresh))

	mux.Handle("DELETE /api/me/scans", s.requireUser(s.handleDeleteAllScans))
	mux.Handle("GET /api/me/export", s.requireUser(s.handleExport))
	mux.Handle("DELETE /api/me", s.requireUser(s.handleDeleteAccount))

	// Runners (pull model, token auth, see internal/runnerapi).
	mux.Handle("POST /runner/v1/register", rl(s.limitAuth, http.HandlerFunc(s.handleRunnerRegister)))
	mux.Handle("POST /runner/v1/jobs/request", s.requireRunner(s.handleRunnerRequest))
	mux.Handle("GET /runner/v1/jobs/{id}/pdf", s.requireRunner(s.handleRunnerPDF))
	mux.Handle("POST /runner/v1/jobs/{id}/heartbeat", s.requireRunner(s.handleRunnerHeartbeat))
	mux.Handle("POST /runner/v1/jobs/{id}/result", s.requireRunner(s.handleRunnerResult))
	mux.Handle("POST /runner/v1/jobs/{id}/release", s.requireRunner(s.handleRunnerRelease))

	mux.HandleFunc("GET /r/{slug}", s.handleSharePage)
	mux.HandleFunc("GET /r-assets/share.css", handleShareCSS)
	mux.HandleFunc("GET /sitemap-shares.xml", s.handleSitemap)
	s.adminRoutes(mux)
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
	}))

	// CSRF: refuse cross-origin state-changing browser requests (runners and
	// command-line clients send no Origin / Sec-Fetch-Site header and pass).
	cop := http.NewCrossOriginProtection()
	h := metrics.Route(mux)
	h = s.auth.Validate(h)
	h = s.auth.Sessions.LoadAndSave(h)
	h = cop.Handler(h)
	// Per-IP rate limit for browsers; runners are authenticated by token and
	// poll often, they are not rate limited by IP.
	inner := h
	limited := httpx.RateLimit(s.limitAPI, s.ipKey, inner)
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/runner/") {
			inner.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	})
	h = httpx.SecureHeaders(s.cfg.Prod(), h)
	h = httpx.Recover(s.log, h)
	h = httpx.Log(s.log, h)
	h = metrics.Middleware(h)
	return h
}

// HTTPServer returns a server with timeouts set (slowloris and friends).
func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr:              s.cfg.HTTPAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       60 * time.Second, // uploads
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
}

func (s *Server) requireUser(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth.UserID(r.Context()) == "" {
			httpx.Error(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		h(w, r)
	})
}

func (s *Server) enqueue(ctx context.Context, args river.JobArgs) error {
	_, err := s.queue.Insert(ctx, args, nil)
	return err
}
