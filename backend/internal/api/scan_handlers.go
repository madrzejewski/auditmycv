package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"atscan/internal/auth"
	"atscan/internal/httpx"
	"atscan/internal/jobargs"
	"atscan/internal/maint"
	"atscan/internal/skills"
	"atscan/internal/store"
)

func (s *Server) owner(r *http.Request) store.Owner {
	return store.Owner{UserID: s.auth.UserID(r.Context()), ClaimHash: auth.ClaimHash(r)}
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} ._()-]+`)

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = unsafeName.ReplaceAllString(name, "_")
	name = strings.Trim(name, " ._")
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(name)[:100])
	}
	if name == "" {
		name = "cv"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name += ".pdf"
	}
	return name
}

// readPDF streams a multipart body: the "file" part (at most max bytes, no
// temporary file) and an optional "project_id" field. Only the PDF magic
// number is checked here: the host never parses the PDF, the sandbox does.
func readPDF(r *http.Request, max int64) (data []byte, filename, projectID, code string) {
	terms := false
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", "", "bad_request"
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", "", "too_large"
		}
		switch part.FormName() {
		case "file":
			data, err = io.ReadAll(io.LimitReader(part, max+1))
			filename = part.FileName()
			if err != nil || int64(len(data)) > max {
				_ = part.Close()
				return nil, "", "", "too_large"
			}
		case "project_id":
			v, _ := io.ReadAll(io.LimitReader(part, 64))
			projectID = strings.TrimSpace(string(v))
		case "terms":
			v, _ := io.ReadAll(io.LimitReader(part, 16))
			terms = strings.TrimSpace(string(v)) == "accepted"
		}
		_ = part.Close()
	}
	if data == nil {
		return nil, "", "", "no_file"
	}
	// The terms of use (AI processing included) are accepted with each upload.
	if !terms {
		return nil, "", "", "terms_required"
	}
	// The PDF header must be within the first 1024 bytes (ISO 32000).
	if len(data) < 64 || !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, "", "", "not_a_pdf"
	}
	return data, filename, projectID, ""
}

var uploadErrors = map[string]struct {
	status int
	title  string
}{
	"bad_request":    {http.StatusBadRequest, "Send the file in a multipart form."},
	"no_file":        {http.StatusBadRequest, "No file received."},
	"too_large":      {http.StatusRequestEntityTooLarge, "Fichier trop volumineux."},
	"not_a_pdf":      {http.StatusUnsupportedMediaType, "This file is not a PDF."},
	"terms_required": {http.StatusBadRequest, "Accept the terms of use to upload a CV."},
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.Limits.MaxUploadBytes+64<<10)

	u := s.auth.CurrentUser(ctx)
	subject := s.subject(r, u)
	// Without an account, prove a human is there (invisible proof of work).
	if u == nil && !s.checkCaptcha(w, r) {
		return
	}

	pdf, name, projectID, code := readPDF(r, s.cfg.Limits.MaxUploadBytes)
	if code != "" {
		e := uploadErrors[code]
		httpx.Error(w, e.status, code, e.title)
		return
	}

	// Daily quotas: the subject's, and for accounts the network's too.
	if err := s.takeQuota(ctx, u, subject, kindScan, dailyLimits(u)[kindScan]); errors.Is(err, store.ErrQuota) {
		httpx.Error(w, http.StatusTooManyRequests, "quota_scans", "Daily analysis limit reached.")
		return
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	if u != nil {
		if err := s.takeQuota(ctx, u, s.networkSubject(r), "scan_network", networkScansPerDay); err != nil {
			s.store.RefundQuota(ctx, subject, kindScan)
			httpx.Error(w, http.StatusTooManyRequests, "quota_scans", "Daily analysis limit reached.")
			return
		}
	}

	sum := sha256.Sum256(pdf)
	n := store.NewScan{
		Filename: sanitizeFilename(name), FileSHA256: sum[:], FileSize: len(pdf), Retention: s.cfg.Limits.Retention,
		TermsAt: time.Now(),
	}
	if u != nil {
		n.UserID = &u.ID
		// Accounts keep the encrypted PDF with the report: it is what lets a
		// report be refreshed with a newer engine. Deleted with the report.
		n.PDFKept = true
		if projectID != "" {
			if _, err := s.store.Project(ctx, projectID, u.ID); err != nil {
				s.store.RefundQuota(ctx, subject, kindScan)
				httpx.Error(w, http.StatusNotFound, "project_not_found", "Project not found.")
				return
			}
			n.ProjectID = &projectID
		}
	} else {
		n.AnonSubject = &subject
		n.ClaimHash = auth.HashClaim(s.auth.ClaimToken(w, r))
	}
	fail := func() {
		s.store.RefundQuota(ctx, subject, kindScan)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
	}
	id, err := s.store.CreateScan(ctx, n)
	if err != nil {
		fail()
		return
	}
	if err := s.files.Put(id, pdf); err != nil {
		_ = s.store.DeleteScan(ctx, id, store.Owner{UserID: deref(n.UserID), ClaimHash: n.ClaimHash}, s.cfg.Limits.Retention)
		fail()
		return
	}
	if _, err := s.store.QueueRun(ctx, id); err != nil {
		_ = s.files.Delete(id)
		_ = s.store.DeleteScan(ctx, id, store.Owner{UserID: deref(n.UserID), ClaimHash: n.ClaimHash}, s.cfg.Limits.Retention)
		if errors.Is(err, store.ErrNoEngine) {
			s.store.RefundQuota(ctx, subject, kindScan)
			httpx.Error(w, http.StatusServiceUnavailable, "no_engine", "The analysis service is under maintenance, try again soon.")
			return
		}
		fail()
		return
	}
	s.audit(r, "upload", deref(n.UserID), id, map[string]any{"filename": n.Filename, "size": n.FileSize,
		"sha256": hex.EncodeToString(n.FileSHA256), "project": deref(n.ProjectID), "terms_accepted": true})
	httpx.JSON(w, http.StatusAccepted, map[string]string{"id": id, "status": "queued"})
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// handleGetScan applies the read rule of store.ViewableScan: an account's
// report for its owner only, an anonymous report for whoever has the link.
func (s *Server) handleGetScan(w http.ResponseWriter, r *http.Request) {
	sc, owned, err := s.store.ViewableScan(r.Context(), r.PathValue("id"), s.owner(r))
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	v := s.viewScan(sc)
	v.Owner = owned
	v.ProjectShared = sc.ShareSlug == nil && s.store.ProjectShared(r.Context(), sc)
	if sc.Status == "done" {
		s.addSkills(r.Context(), v, sc)
	}
	if runs, err := s.store.ScanRuns(r.Context(), sc.ID); err == nil {
		v.Runs = runs
	}
	if c, err := s.store.CurrentEngine(r.Context()); err == nil {
		v.CurrentEngine = c.Version
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, v)
}

func (s *Server) handleListScans(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListScans(r.Context(), s.auth.UserID(r.Context()), 200)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	type item struct {
		ID        string     `json:"id"`
		Status    string     `json:"status"`
		Filename  string     `json:"filename"`
		Score     *int       `json:"score"`
		Pages     *int       `json:"pages"`
		Keep      bool       `json:"keep"`
		Shared    bool       `json:"shared"`
		HasMatch  bool       `json:"has_match"`
		CreatedAt time.Time  `json:"created_at"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	out := make([]item, 0, len(list))
	for _, sc := range list {
		out = append(out, item{sc.ID, sc.Status, sc.Filename, sc.ATSScore, sc.Pages, sc.Keep, sc.ShareSlug != nil,
			len(sc.Match) > 0, sc.CreatedAt, sc.ExpiresAt})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"scans": out})
}

func (s *Server) handleDeleteScan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteScan(r.Context(), id, s.owner(r), s.cfg.Limits.Retention); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	_ = s.files.Delete(id) // if the analysis had not run yet
	s.audit(r, "scan_delete", s.auth.UserID(r.Context()), id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// startAI checks the account and the quota, then queues one AI task.
func (s *Server) startAI(w http.ResponseWriter, r *http.Request, sc *store.Scan, task string) bool {
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	if u == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return false
	}
	if !s.cfg.AIEnabled() {
		httpx.Error(w, http.StatusServiceUnavailable, "ai_disabled", "The AI analysis is not available.")
		return false
	}
	if !u.Verified() {
		httpx.Error(w, http.StatusForbidden, "email_unverified", "Confirm your email address to use the AI.")
		return false
	}
	if sc.Status != "done" {
		httpx.Error(w, http.StatusConflict, "scan_not_ready", "The PDF analysis is not finished.")
		return false
	}
	if st := sc.AIStatus[task]; st == "queued" || st == "running" {
		httpx.JSON(w, http.StatusAccepted, map[string]string{"status": st})
		return false
	}
	subject := s.subject(r, u)
	if err := s.takeQuota(ctx, u, subject, kindAI, aiPerDay); err != nil {
		httpx.Error(w, http.StatusTooManyRequests, "quota_ai", "Daily AI limit reached.")
		return false
	}
	if err := s.takeQuota(ctx, u, s.networkSubject(r), "ai_network", networkAIPerDay); err != nil {
		s.store.RefundQuota(ctx, subject, kindAI)
		httpx.Error(w, http.StatusTooManyRequests, "quota_ai", "Daily AI limit reached.")
		return false
	}
	if err := s.store.SetAIStatus(ctx, sc.ID, task, "queued"); err != nil {
		s.store.RefundQuota(ctx, subject, kindAI)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return false
	}
	if err := s.enqueue(ctx, jobargs.AIArgs{ScanID: sc.ID, Task: task, Subject: subject, Lang: siteLang(r)}); err != nil {
		s.store.RefundQuota(ctx, subject, kindAI)
		_ = s.store.SetAIStatus(ctx, sc.ID, task, "failed:error")
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return false
	}
	// The CV text goes to the AI provider: recorded.
	s.audit(r, "ai_request", u.ID, sc.ID, map[string]any{"task": task})
	return true
}

func (s *Server) handleAICV(w http.ResponseWriter, r *http.Request) {
	sc, err := s.store.OwnedScan(r.Context(), r.PathValue("id"), s.owner(r))
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	if len(sc.AICV) > 0 {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "done"})
		return
	}
	if s.startAI(w, r, sc, "cv") {
		httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
	}
}

// handleJob stores a pasted job ad and queues its analysis and the match.
// No URL fetching on purpose: fetching user-given URLs from the server is
// an SSRF door, and job boards forbid scraping anyway.
func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !httpx.Decode(w, r, int64(s.cfg.Limits.MaxJobChars*4+1024), &in) {
		return
	}
	text := strings.TrimSpace(strings.ToValidUTF8(in.Text, ""))
	if n := utf8.RuneCountInString(text); n < 200 || n > s.cfg.Limits.MaxJobChars {
		httpx.Error(w, http.StatusBadRequest, "job_length", "The job ad must be between 200 characters and the allowed limit.")
		return
	}
	ctx := r.Context()
	o := s.owner(r)
	sc, err := s.store.OwnedScan(ctx, r.PathValue("id"), o)
	if err != nil || sc.UserID == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	if st := sc.AIStatus["match"]; st == "queued" || st == "running" {
		httpx.Error(w, http.StatusConflict, "busy", "A comparison is already running.")
		return
	}
	if err := s.store.SetJobText(ctx, sc.ID, o, text); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	// Keywords of the ad, counted in the anonymous job statistics.
	cat := skills.Default()
	hits := cat.Find(text)
	if err := s.store.SetJobSkills(ctx, sc.ID, hits, cat.Classify(hits, "")[0].Family); err != nil {
		s.log.Warn("job skills", "err", err)
	}
	sc.AIStatus = map[string]string{}
	if s.startAI(w, r, sc, "match") {
		httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
	}
}

func (s *Server) handleKeep(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep bool `json:"keep"`
	}
	if !httpx.Decode(w, r, 256, &in) {
		return
	}
	u := s.auth.CurrentUser(r.Context())
	if u == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	if err := s.store.SetKeep(r.Context(), r.PathValue("id"), u.ID, in.Keep, s.cfg.Limits.Retention); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var slugEncoding = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

func newSlug() string {
	b := make([]byte, 10) // 80 bits: not guessable, not enumerable
	_, _ = rand.Read(b)
	return slugEncoding.EncodeToString(b)
}

func (s *Server) handleShare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	if u == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	sc, err := s.store.OwnedScan(ctx, r.PathValue("id"), s.owner(r))
	if err != nil || sc.Status != "done" {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	if sc.ShareSlug != nil {
		httpx.JSON(w, http.StatusOK, map[string]string{"share_url": s.cfg.PublicURL + "/r/" + *sc.ShareSlug})
		return
	}
	if err := s.takeQuota(ctx, u, s.subject(r, u), kindShare, sharesPerDay); err != nil {
		httpx.Error(w, http.StatusTooManyRequests, "quota_share", "Daily share limit reached.")
		return
	}
	slug := newSlug()
	if err := s.store.SetShare(ctx, sc.ID, u.ID, &slug, s.cfg.Limits.Retention); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "share", u.ID, sc.ID, nil)
	httpx.JSON(w, http.StatusCreated, map[string]string{"share_url": s.cfg.PublicURL + "/r/" + slug})
}

func (s *Server) handleUnshare(w http.ResponseWriter, r *http.Request) {
	if err := s.store.SetShare(r.Context(), r.PathValue("id"), s.auth.UserID(r.Context()), nil, s.cfg.Limits.Retention); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	s.audit(r, "unshare", s.auth.UserID(r.Context()), r.PathValue("id"), nil)
	w.WriteHeader(http.StatusNoContent)
}

// --- account data (GDPR) ---------------------------------------------------------

// deleteUserFiles removes the stored PDFs of a user's scans.
func (s *Server) deleteUserFiles(r *http.Request, userID string) {
	ids, _ := s.store.UserScanIDs(r.Context(), userID)
	for _, id := range ids {
		_ = s.files.Delete(id)
	}
}

func (s *Server) handleDeleteAllScans(w http.ResponseWriter, r *http.Request) {
	s.deleteUserFiles(r, s.auth.UserID(r.Context()))
	n, err := s.store.DeleteAllScans(r.Context(), s.auth.UserID(r.Context()))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "scans_delete_all", s.auth.UserID(r.Context()), "", map[string]any{"deleted": n})
	httpx.JSON(w, http.StatusOK, map[string]int64{"deleted": n})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id := s.auth.UserID(r.Context())
	out, err := s.store.ExportUser(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "export", id, "", nil)
	w.Header().Set("Content-Disposition", `attachment; filename="auditmycv-export.json"`)
	httpx.JSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	if u == nil || !strings.EqualFold(strings.TrimSpace(in.Confirm), u.Email) {
		httpx.Error(w, http.StatusBadRequest, "confirm_mismatch", "Type your email address to confirm.")
		return
	}
	if err := maint.DeleteAccount(ctx, s.store, s.files, u); err != nil {
		s.log.Error("delete account", "user", u.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.audit(r, "account_delete", u.ID, "", map[string]any{"email": u.Email})
	_ = s.auth.Logout(ctx)
	w.WriteHeader(http.StatusNoContent)
}

// siteLang is the language of the page that made the request ("lang" query
// parameter set by the website), else the browser's, French by default.
func siteLang(r *http.Request) string {
	if l := r.URL.Query().Get("lang"); l == "fr" || l == "en" {
		return l
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "en") {
		return "en"
	}
	return "fr"
}
