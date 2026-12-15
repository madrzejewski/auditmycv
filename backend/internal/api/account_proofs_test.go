package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"atscan/internal/auth"
	"atscan/internal/captcha"
	"atscan/internal/config"
	"atscan/internal/store"
)

const legacyAdminEmail = "operator@example.test"
const legacyAdminPassword = "legacy operator password"

// The test creates a fresh database beside TEST_DATABASE_URL and drops it on exit.
func accountTestStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL account tests")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "account_proofs_" + strings.ToLower(auth.RandomToken()[:14])
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+ident); err != nil {
			t.Error(err)
		}
		admin.Close(ctx)
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	st, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	goose.SetBaseFS(nil)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(st.Pool)
	err = goose.UpToContext(ctx, db, "../store/migrations", 1)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(legacyAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, email_verified_at, is_admin)
		VALUES ($1, $2, now(), true)`, legacyAdminEmail, hash)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, email_verified_at, is_admin) VALUES
		('pending@example.test', 'legacy', NULL, false), ('verified@example.test', 'legacy', now(), false);
		INSERT INTO scans (user_id, filename, file_sha256, file_size)
		SELECT id, 'legacy-resume.pdf', 'hash', 12 FROM users WHERE is_admin;
		INSERT INTO sessions (token,data,expiry) VALUES ('old','opaque',now() + interval '1 day');
		INSERT INTO login_tokens (token_hash, user_id, purpose, expires_at) SELECT 'old', id, 'magic', now() + interval '1 day' FROM users WHERE email = 'pending@example.test'`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"pending@example.test", "verified@example.test", legacyAdminEmail} {
		u, err := st.UserByEmail(ctx, email)
		if err != nil {
			t.Fatal(err)
		}
		if u.PasswordHash != nil || u.IsAdmin != (email == legacyAdminEmail) {
			t.Fatalf("unexpected legacy password state for %s", email)
		}
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM login_tokens) + (SELECT count(*) FROM sessions)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("legacy sessions and links: %d, %v", n, err)
	}
	return st
}

type accountTestMail chan string

func (m accountTestMail) Send(_ context.Context, _, _, body string) error { m <- body; return nil }

func (m accountTestMail) token(t *testing.T) string {
	t.Helper()
	select {
	case msg := <-m:
		match := regexp.MustCompile(`token=([A-Za-z0-9_-]{43})`).FindStringSubmatch(msg)
		if len(match) != 2 {
			t.Fatal("missing email token")
		}
		return match[1]
	case <-time.After(5 * time.Second):
		t.Fatal("test mailbox did not receive a link")
		return ""
	}
}

type accountBrowser struct {
	t       *testing.T
	server  *Server
	handler http.Handler
	cookies *cookiejar.Jar
}

func (b accountBrowser) request(method, path string, body map[string]string, status int) map[string]any {
	b.t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://example.test"+path, bytes.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	for _, c := range b.cookies.Cookies(r.URL) {
		r.AddCookie(c)
	}
	if strings.HasSuffix(path, "/signup") || strings.HasSuffix(path, "/login") || strings.HasSuffix(path, "/request") {
		ch, err := b.server.captcha.New()
		if err != nil {
			b.t.Fatal(err)
		}
		sol := captcha.Solution{Algorithm: ch.Algorithm, Challenge: ch.Challenge, Salt: ch.Salt, Signature: ch.Signature, Number: 0}
		p, err := json.Marshal(sol)
		if err != nil {
			b.t.Fatal(err)
		}
		r.Header.Set("X-Captcha", base64.StdEncoding.EncodeToString(p))
	}
	w := httptest.NewRecorder()
	b.handler.ServeHTTP(w, r)
	response := w.Result()
	defer response.Body.Close()
	if w.Code != status {
		b.t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	b.cookies.SetCookies(r.URL, response.Cookies())
	out := map[string]any{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			b.t.Fatal(err)
		}
	}
	return out
}

func (b accountBrowser) account(want string) {
	b.t.Helper()
	me := b.request("GET", "/api/me", nil, 200)
	if want == "" && me["user"] == nil {
		return
	}
	u, ok := me["user"].(map[string]any)
	if !ok || u["email"] != want {
		b.t.Fatalf("unexpected account, wanted %q", want)
	}
}

func TestAccountProofs(t *testing.T) {
	st := accountTestStore(t)
	ctx := t.Context()
	mailbox := make(accountTestMail, 12)
	s := New(Deps{Cfg: &config.Config{PublicURL: "http://example.test", QuotasDisabled: true}, Store: st, Auth: auth.New(st, false), Mail: mailbox, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	s.captcha = captcha.New([]byte("test key"), 0, time.Minute)
	h := s.Handler()
	browser := func() accountBrowser { j, _ := cookiejar.New(nil); return accountBrowser{t, s, h, j} }
	t.Run("legacy administrator recovery", func(t *testing.T) {
		admin := browser()
		admin.t = t
		admin.request("POST", "/api/auth/login", map[string]string{"email": legacyAdminEmail, "password": legacyAdminPassword}, 401)
		admin.request("POST", "/api/auth/magic/request", map[string]string{"email": legacyAdminEmail}, 202)
		admin.request("POST", "/api/auth/magic/verify", map[string]string{"token": mailbox.token(t)}, 200)
		admin.account(legacyAdminEmail)
		changed, err := auth.EnsureAdmin(ctx, st, legacyAdminEmail, "fresh vault password")
		if err != nil || !changed {
			t.Fatalf("reprovision migrated administrator: changed=%v err=%v", changed, err)
		}
		admin.account("")
		admin.request("POST", "/api/auth/login", map[string]string{"email": legacyAdminEmail, "password": "fresh vault password"}, 200)
		me := admin.request("GET", "/api/me", nil, 200)
		if user, ok := me["user"].(map[string]any); !ok || user["admin"] != true {
			t.Fatal("administrator role missing after recovery")
		}
		if scans := admin.request("GET", "/api/scans", nil, 200); len(scans["scans"].([]any)) != 1 {
			t.Fatal("legacy scan missing after recovery")
		}
	})
	first, other, owner := browser(), browser(), browser()
	const email = "owner@example.test"
	const password = "verified password"
	creds := map[string]string{"email": email, "password": "unverified password"}
	var links []string
	for _, b := range []accountBrowser{first, other} {
		if got := b.request("POST", "/api/auth/signup", creds, 202); len(got) != 1 || got["status"] != "check_email" {
			t.Fatal("signup response differs")
		}
		b.account("")
		links = append(links, mailbox.token(t))
	}
	firstToken, secondToken := links[0], links[1]
	first.request("POST", "/api/auth/login", creds, 401)
	// A second account uses this browser. Merely opening a link must preserve
	// both its account and its anonymous reports until separately confirmed.
	const previousEmail = "verified@example.test"
	owner.request("POST", "/api/auth/magic/request", map[string]string{"email": previousEmail}, 202)
	owner.request("POST", "/api/auth/magic/verify", map[string]string{"token": mailbox.token(t)}, 200)
	owner.account(previousEmail)
	claim := auth.RandomToken()
	home, _ := url.Parse("http://example.test/")
	owner.cookies.SetCookies(home, []*http.Cookie{{Name: auth.ClaimCookie, Value: claim, Path: "/"}})
	_, err := st.Pool.Exec(ctx, `INSERT INTO scans (claim_hash,filename,file_sha256,file_size) VALUES ($1,'resume.pdf','hash',12)`, auth.HashClaim(claim))
	if err != nil {
		t.Fatal(err)
	}
	open := map[string]string{"token": firstToken, "kind": "magic"}
	preview := owner.request("POST", "/api/auth/magic/verify", open, 200)
	if preview["status"] != "confirm_email" || preview["email"] != email {
		t.Fatal("recipient confirmation missing")
	}
	owner.account(previousEmail)
	open["confirm_email"] = "another@example.test"
	owner.request("POST", "/api/auth/magic/verify", open, 400)
	open["confirm_email"] = email
	owner.request("POST", "/api/auth/magic/verify", open, 200)
	owner.account(email)
	owner.request("POST", "/api/auth/magic/verify", open, 400)
	first.account("")
	first.request("POST", "/api/auth/login", creds, 401)
	if me := owner.request("GET", "/api/me", nil, 200); me["can_import"] != true {
		t.Fatal("anonymous reports missing before voluntary import")
	}
	owner.request("POST", "/api/me/scans/import", map[string]string{"confirm_email": previousEmail}, 403)
	if scans := owner.request("GET", "/api/scans", nil, 200); len(scans["scans"].([]any)) != 0 {
		t.Fatal("report attached before confirmation")
	}
	if res := owner.request("POST", "/api/me/scans/import", map[string]string{"confirm_email": email}, 200); res["imported"] != float64(1) {
		t.Fatal("expected one confirmed import")
	}
	if res := owner.request("POST", "/api/me/scans/import", map[string]string{"confirm_email": email}, 200); res["imported"] != float64(0) {
		t.Fatal("expected idempotent import")
	}
	if scans := owner.request("GET", "/api/scans", nil, 200); len(scans["scans"].([]any)) != 1 {
		t.Fatal("confirmed report missing from account")
	}
	other.request("POST", "/api/auth/magic/verify", map[string]string{"token": secondToken}, 200)
	other.account(email)
	owner.request("POST", "/api/auth/password", map[string]string{"password": password}, 204)
	owner.account(email)
	other.account("")
	other.request("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, 200)
	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	verify := auth.RandomToken()
	if err := s.auth.IssueLink(ctx, u, verify, "verify"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetEmail(ctx, u, email); err != nil {
		t.Fatal(err)
	}
	owner.account(email)
	if err := st.SetEmail(ctx, u, "updated@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetEmail(ctx, u, "another@example.test"); err == nil {
		t.Fatal("stale identity changed the address")
	}
	if err := s.auth.IssueLink(ctx, u, auth.RandomToken(), "magic"); err == nil {
		t.Fatal("stale address issued link")
	}
	owner.account("")
	owner.request("POST", "/api/auth/magic/verify", map[string]string{"kind": "verify", "token": verify, "confirm_email": email}, 400)
	const updated = "updated@example.test"
	owner.request("POST", "/api/auth/magic/request", map[string]string{"email": updated}, 202)
	owner.request("POST", "/api/auth/magic/verify", map[string]string{"token": mailbox.token(t)}, 200)
	owner.account(updated)
	owner.request("POST", "/api/auth/magic/request", map[string]string{"email": updated}, 202)
	pending := mailbox.token(t)
	changed, err := auth.EnsureAdmin(ctx, st, updated, "operator password")
	if err != nil || !changed {
		t.Fatalf("promotion: changed=%v err=%v", changed, err)
	}
	admin, err := st.UserByEmail(ctx, updated)
	if err != nil {
		t.Fatal(err)
	}
	owner.account("")
	owner.request("POST", "/api/auth/magic/verify", map[string]string{"token": pending, "confirm_email": updated}, 400)
	owner.request("POST", "/api/auth/login", map[string]string{"email": updated, "password": "operator password"}, 200)
	adminLink := auth.RandomToken()
	if err := s.auth.IssueLink(ctx, admin, adminLink, "magic"); err != nil {
		t.Fatal(err)
	}
	changed, err = auth.EnsureAdmin(ctx, st, updated, "operator password")
	if err != nil || changed {
		t.Fatalf("repeated provisioning: changed=%v err=%v", changed, err)
	}
	owner.account(updated)
	if _, err := st.LoginTokenRecipient(ctx, "magic", adminLink); err != nil {
		t.Fatal("repeat provisioning expired a legitimate link")
	}
	target, err := st.UserByEmail(ctx, "verified@example.test")
	if err != nil {
		t.Fatal(err)
	}
	act := "/api/admin/users/" + target.ID + "/impersonate"
	owner.request("POST", act, nil, 200)
	owner.account(target.Email)
	owner.request("POST", "/api/admin/impersonate/stop", nil, 204)
	owner.account(updated)
	owner.request("POST", act, nil, 200)
	if _, err := st.RevokeSessions(ctx, admin.ID); err != nil {
		t.Fatal(err)
	}
	owner.request("POST", "/api/admin/impersonate/stop", nil, 401)
	owner.account("")
	owner.request("POST", "/api/auth/login", map[string]string{"email": updated, "password": "operator password"}, 200)
	changed, err = auth.EnsureAdmin(ctx, st, updated, "rotated password")
	if err != nil || !changed {
		t.Fatalf("password rotation: changed=%v err=%v", changed, err)
	}
	owner.account("")
	if _, err := st.LoginTokenRecipient(ctx, "magic", adminLink); err == nil {
		t.Fatal("rotation retained an outstanding link")
	}
	owner.request("POST", "/api/auth/login", map[string]string{"email": updated, "password": "rotated password"}, 200)
}
