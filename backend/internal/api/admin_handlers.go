package api

// Admin API (/api/admin/*), for accounts with is_admin. Every action that
// changes something is written to the audit log with the admin's IP. Heavy
// or bulk maintenance stays on the command line (cmd/api), not here.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"atscan/internal/auth"
	"atscan/internal/httpx"
	"atscan/internal/maint"
	"atscan/internal/store"
)

// audit records an action of the current session (the admin behind it while
// impersonating) about the account userID. Failures are logged, not fatal.
func (s *Server) audit(r *http.Request, action, userID, target string, details map[string]any) {
	ctx := r.Context()
	e := store.AuditEntry{Action: action}
	if userID != "" {
		e.UserID = &userID
	}
	if target != "" {
		e.Target = &target
	}
	actor := s.auth.Impersonator(ctx)
	if actor == "" {
		actor = s.auth.UserID(ctx)
	}
	if actor != "" {
		e.ActorID = &actor
		if u, err := s.store.UserByID(ctx, actor); err == nil {
			e.ActorEmail = &u.Email
		}
		if actor != s.auth.UserID(ctx) {
			if details == nil {
				details = map[string]any{}
			}
			details["impersonating"] = true
		}
	}
	if ip := httpx.ClientIP(r, s.cfg.TrustedProxies); ip.IsValid() {
		v := ip.Unmap().String()
		e.IP = &v
	}
	if ua := r.UserAgent(); ua != "" {
		e.UserAgent = &ua
	}
	if details != nil {
		e.Details, _ = json.Marshal(details)
	}
	if err := s.store.Audit(context.WithoutCancel(ctx), e); err != nil {
		s.log.Error("audit", "action", action, "err", err)
	}
}

// requireAdmin answers 404 to everyone else: the admin API does not exist
// for them.
func (s *Server) requireAdmin(h func(http.ResponseWriter, *http.Request, *store.User)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := s.auth.CurrentUser(r.Context())
		if u == nil || !u.IsAdmin || s.auth.Impersonator(r.Context()) != "" {
			httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r, u)
	})
}

func (s *Server) adminRoutes(mux *http.ServeMux) {
	a := s.requireAdmin
	mux.Handle("GET /api/admin/overview", a(s.handleAdminOverview))
	mux.Handle("GET /api/admin/runs", a(s.handleAdminRuns))
	mux.Handle("GET /api/admin/runs/{id}", a(s.handleAdminRun))
	mux.Handle("POST /api/admin/runs/{id}/requeue", a(s.handleAdminRequeue))
	mux.Handle("POST /api/admin/runs/{id}/cancel", a(s.handleAdminCancel))
	mux.Handle("GET /api/admin/jobs", a(s.handleAdminJobs))
	mux.Handle("GET /api/admin/runners", a(s.handleAdminRunners))
	mux.Handle("PUT /api/admin/runners/{id}", a(s.handleAdminRunner))
	mux.Handle("GET /api/admin/users", a(s.handleAdminUsers))
	mux.Handle("GET /api/admin/users/{id}", a(s.handleAdminUser))
	mux.Handle("PATCH /api/admin/users/{id}", a(s.handleAdminEditUser))
	mux.Handle("POST /api/admin/users/{id}/password", a(s.handleAdminPassword))
	mux.Handle("POST /api/admin/users/{id}/reset", a(s.handleAdminReset))
	mux.Handle("POST /api/admin/users/{id}/revoke", a(s.handleAdminRevoke))
	mux.Handle("GET /api/admin/users/{id}/export", a(s.handleAdminExport))
	mux.Handle("DELETE /api/admin/users/{id}", a(s.handleAdminDeleteUser))
	mux.Handle("POST /api/admin/users/{id}/impersonate", a(s.handleAdminImpersonate))
	mux.Handle("GET /api/admin/audit", a(s.handleAdminAudit))
	mux.Handle("POST /api/admin/purge", a(s.handleAdminPurge))
	// Called as the impersonated user: checked against the session instead.
	mux.Handle("POST /api/admin/impersonate/stop", s.requireUser(s.handleStopImpersonating))
}

func limitParam(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func internalError(w http.ResponseWriter) {
	httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
}

func notFoundError(w http.ResponseWriter) {
	httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
}

// --- queue, runs, runners -----------------------------------------------------

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request, _ *store.User) {
	o, err := s.store.AdminOverview(r.Context())
	if err != nil {
		s.log.Error("admin overview", "err", err)
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (s *Server) handleAdminRuns(w http.ResponseWriter, r *http.Request, _ *store.User) {
	q := r.URL.Query()
	runs, err := s.store.AdminRuns(r.Context(), q.Get("state"), q.Get("scan"), limitParam(r, 100))
	if err != nil {
		s.log.Error("admin runs", "err", err)
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleAdminRun(w http.ResponseWriter, r *http.Request, _ *store.User) {
	run, rep, err := s.store.AdminRunDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		notFoundError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"run": run, "report": rep, "pdf_present": s.files.Exists(run.ScanID)})
}

func (s *Server) handleAdminRequeue(w http.ResponseWriter, r *http.Request, _ *store.User) {
	run, _, err := s.store.AdminRunDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		notFoundError(w)
		return
	}
	if !s.files.Exists(run.ScanID) {
		httpx.Error(w, http.StatusConflict, "file_missing", "The PDF is no longer stored: cannot requeue.")
		return
	}
	if _, err := s.store.RequeueRun(r.Context(), run.ID); err != nil {
		httpx.Error(w, http.StatusConflict, "not_requeueable", "This analysis is finished.")
		return
	}
	s.audit(r, "admin_run_requeue", deref(run.UserID), run.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminCancel(w http.ResponseWriter, r *http.Request, _ *store.User) {
	run, _, err := s.store.AdminRunDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		notFoundError(w)
		return
	}
	if err := s.store.CancelRun(r.Context(), run.ID); err != nil {
		httpx.Error(w, http.StatusConflict, "not_cancellable", "This analysis is neither queued nor running.")
		return
	}
	s.audit(r, "admin_run_cancel", deref(run.UserID), run.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminJobs(w http.ResponseWriter, r *http.Request, _ *store.User) {
	jobs, err := s.store.BackgroundJobs(r.Context(), r.URL.Query().Get("state"), limitParam(r, 50))
	if err != nil {
		s.log.Error("admin jobs", "err", err)
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleAdminRunners(w http.ResponseWriter, r *http.Request, _ *store.User) {
	list, err := s.store.RunnerStats(r.Context())
	if err != nil {
		s.log.Error("admin runners", "err", err)
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"runners": list})
}

func (s *Server) handleAdminRunner(w http.ResponseWriter, r *http.Request, _ *store.User) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	id := r.PathValue("id")
	if err := s.store.SetRunnerEnabled(r.Context(), id, in.Enabled); err != nil {
		notFoundError(w)
		return
	}
	action := "admin_runner_disable"
	if in.Enabled {
		action = "admin_runner_enable"
	}
	s.audit(r, action, "", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// --- accounts ---------------------------------------------------------------------

func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request, _ *store.User) {
	users, err := s.store.AdminUsers(r.Context(), strings.TrimSpace(r.URL.Query().Get("q")), limitParam(r, 50))
	if err != nil {
		s.log.Error("admin users", "err", err)
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"users": users})
}

type adminScan struct {
	ID        string     `json:"id"`
	Filename  string     `json:"filename"`
	Status    string     `json:"status"`
	ErrorCode *string    `json:"error_code"`
	Score     *int       `json:"score"`
	Project   *string    `json:"project_id"`
	Shared    bool       `json:"shared"`
	Keep      bool       `json:"keep"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (s *Server) handleAdminUser(w http.ResponseWriter, r *http.Request, _ *store.User) {
	ctx := r.Context()
	u, err := s.store.AdminUser(ctx, r.PathValue("id"))
	if err != nil {
		notFoundError(w)
		return
	}
	scans, _ := s.store.ListScans(ctx, u.ID, 200)
	list := make([]adminScan, 0, len(scans))
	for _, sc := range scans {
		list = append(list, adminScan{ID: sc.ID, Filename: sc.Filename, Status: sc.Status, ErrorCode: sc.ErrorCode,
			Score: sc.ATSScore, Project: sc.ProjectID, Shared: sc.ShareSlug != nil, Keep: sc.Keep, CreatedAt: sc.CreatedAt,
			ExpiresAt: sc.ExpiresAt})
	}
	entries, _ := s.store.AuditLog(ctx, store.AuditFilter{UserID: u.ID, Limit: 50})
	s.audit(r, "admin_user_view", u.ID, "", nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"user": u, "scans": list, "audit": entries})
}

// adminTarget loads the account an admin acts on. Other admins are managed
// from the command line only.
func (s *Server) adminTarget(w http.ResponseWriter, r *http.Request, self *store.User) *store.User {
	u, err := s.store.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		notFoundError(w)
		return nil
	}
	if u.IsAdmin || u.ID == self.ID {
		httpx.Error(w, http.StatusForbidden, "admin_target", "Admin accounts are managed from the command line.")
		return nil
	}
	return u
}

func (s *Server) handleAdminEditUser(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	email, err := auth.NormalizeEmail(in.Email)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_email", "Invalid email address.")
		return
	}
	ctx := r.Context()
	if email == u.Email {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.store.SetEmail(ctx, u, email); errors.Is(err, store.ErrEmailTaken) {
		httpx.Error(w, http.StatusConflict, "email_taken", "This address is already used by another account.")
		return
	} else if err != nil {
		internalError(w)
		return
	}
	s.audit(r, "admin_user_email", u.ID, "", map[string]any{"from": u.Email, "to": email})
	if nu, err := s.store.UserByID(ctx, u.ID); err == nil {
		s.sendVerify(ctx, nu, siteLang(r))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminPassword(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "The password must be 10 to 128 characters long.")
		return
	}
	ctx := r.Context()
	if !u.Verified() {
		httpx.Error(w, http.StatusConflict, "email_unverified", "Confirm the email address first.")
		return
	}
	if _, err := s.store.SetPassword(ctx, u, hash); err != nil {
		internalError(w)
		return
	}
	s.audit(r, "admin_user_password", u.ID, "", nil)
	w.WriteHeader(http.StatusNoContent)
}

// handleAdminReset starts the lost-password procedure: a login link by email,
// after which the user sets a new password from the account page.
func (s *Server) handleAdminReset(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	s.sendMagicLink(r.Context(), u, siteLang(r))
	s.audit(r, "admin_user_reset", u.ID, "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRevoke(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	if _, err := s.store.RevokeSessions(r.Context(), u.ID); err != nil {
		internalError(w)
		return
	}
	s.audit(r, "admin_user_revoke", u.ID, "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminExport(w http.ResponseWriter, r *http.Request, _ *store.User) {
	id := r.PathValue("id")
	data, err := s.store.ExportUser(r.Context(), id)
	if err != nil {
		notFoundError(w)
		return
	}
	s.audit(r, "admin_user_export", id, "", nil)
	w.Header().Set("Content-Disposition", `attachment; filename="auditmycv-export-`+id+`.json"`)
	httpx.JSON(w, http.StatusOK, data)
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(in.Confirm), u.Email) {
		httpx.Error(w, http.StatusBadRequest, "confirm_mismatch", "Type the account's email address to confirm.")
		return
	}
	if err := maint.DeleteAccount(r.Context(), s.store, s.files, u); err != nil {
		s.log.Error("admin delete account", "user", u.ID, "err", err)
		internalError(w)
		return
	}
	s.audit(r, "admin_user_delete", u.ID, "", map[string]any{"email": u.Email})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminImpersonate(w http.ResponseWriter, r *http.Request, self *store.User) {
	u := s.adminTarget(w, r, self)
	if u == nil {
		return
	}
	// Logged before the switch, as the admin.
	s.audit(r, "admin_impersonate", u.ID, "", map[string]any{"email": u.Email})
	if err := s.auth.Impersonate(r.Context(), self, u); err != nil {
		internalError(w)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": viewUser(u)})
}

func (s *Server) handleStopImpersonating(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.auth.Impersonator(ctx) == "" {
		httpx.Error(w, http.StatusBadRequest, "not_impersonating", "No \"log in as\" session running.")
		return
	}
	userID := s.auth.UserID(ctx)
	s.audit(r, "admin_impersonate_stop", userID, "", nil)
	if _, _, err := s.auth.StopImpersonating(ctx); err != nil {
		internalError(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- audit and maintenance -------------------------------------------------------------

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request, _ *store.User) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	f := store.AuditFilter{UserID: strings.TrimSpace(q.Get("user")), IP: strings.TrimSpace(q.Get("ip")),
		Action: q.Get("action"), Target: strings.TrimSpace(q.Get("target")), Before: before, Limit: limitParam(r, 100)}
	// An email is accepted in place of the account id.
	if strings.Contains(f.UserID, "@") {
		if u, err := s.store.UserByEmail(r.Context(), strings.ToLower(f.UserID)); err == nil {
			f.UserID = u.ID
		}
	}
	entries, err := s.store.AuditLog(r.Context(), f)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_filter", "Invalid filter (IP address?).")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleAdminPurge runs a housekeeping pass now (what the hourly job does).
func (s *Server) handleAdminPurge(w http.ResponseWriter, r *http.Request, _ *store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	rep, err := maint.Housekeep(ctx, s.store, s.files, s.log)
	if err != nil {
		s.log.Error("admin purge", "err", err)
		internalError(w)
		return
	}
	s.audit(r, "admin_purge", "", "", map[string]any{"report": rep})
	httpx.JSON(w, http.StatusOK, rep)
}
