// Package dockerguard is a filtering proxy in front of the Docker socket.
//
// The runner starts one sandbox container per PDF. With the raw socket it
// could start any container (privileged, host mounts...), which is root on
// the host. Through this proxy it can only do what `docker run` of a sandbox
// needs: create a container that matches the sandbox profile (engine image,
// no network, read-only, no capabilities, non-root, the configured runtime),
// attach to it, start it, wait for it, kill and remove it, and inspect the
// engine images. Everything else is refused (403).
package dockerguard

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SandboxLabel marks the containers created through the guard; container
// endpoints only accept containers that carry it.
const SandboxLabel = "org.atscan.sandbox"

// Policy is what a sandbox container may be.
type Policy struct {
	MemoryBytes int64    // largest permitted sandbox allocation
	Images      []string // allowed images, exact references (registry/ns/atscan-analyzer:2.2.1)
	Runtime     string   // required runtime (kata, runsc); empty: the default runtime only
}

type Guard struct {
	upstream string // path of the real Docker socket
	policy   Policy
	log      *slog.Logger
	client   *http.Client
}

func New(upstream string, policy Policy, log *slog.Logger) *Guard {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", upstream)
	}
	return &Guard{upstream: upstream, policy: policy, log: log,
		client: &http.Client{Transport: &http.Transport{DialContext: dial, DisableCompression: true}}}
}

var (
	reVersion   = regexp.MustCompile(`^/v[0-9]+\.[0-9]+(/.*)$`)
	reID        = regexp.MustCompile(`^[a-f0-9]{64}$`)
	reContainer = regexp.MustCompile(`^/containers/([A-Za-z0-9][A-Za-z0-9_.-]{0,127})(/(attach|start|wait|kill|json))?$`)
	reImage     = regexp.MustCompile(`^/images/(.+)/json$`)
	reName      = regexp.MustCompile(`^atscan-[A-Za-z0-9-]{1,64}$`)
)

func (g *Guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if m := reVersion.FindStringSubmatch(path); m != nil {
		path = m[1]
	}
	// Build the upstream request from just the allowed method, path and
	// query. No client headers, transfer encodings or bodies cross implicitly.
	out, _ := http.NewRequestWithContext(r.Context(), r.Method, "http://docker", nil)
	out.URL.Path, out.URL.RawQuery = r.URL.Path, r.URL.RawQuery
	if err := g.allow(r, out, path); err != nil {
		g.log.Warn("denied", "method", r.Method, "reason", err.Error())
		http.Error(w, `{"message":"dockerguard: `+err.Error()+`"}`, http.StatusForbidden)
		return
	}
	if strings.HasSuffix(path, "/attach") {
		g.hijack(w, out)
		return
	}
	g.forward(w, out)
}

func (g *Guard) allow(r, out *http.Request, path string) error {
	if strings.Contains(path, "..") || strings.Contains(path, "//") {
		return errors.New("bad path")
	}
	if path == "/containers/create" && r.Method == http.MethodPost {
		return g.allowCreate(r, out)
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return errors.New("body not allowed")
	}
	switch {
	case path == "/_ping" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		return nil
	case path == "/version" && r.Method == http.MethodGet:
		return nil
	}
	if m := reImage.FindStringSubmatch(path); m != nil && r.Method == http.MethodGet {
		if !slices.Contains(g.policy.Images, m[1]) {
			return fmt.Errorf("image %q not allowed", m[1])
		}
		return nil
	}
	m := reContainer.FindStringSubmatch(path)
	if m == nil {
		return errors.New("endpoint not allowed")
	}
	action := m[3]
	switch {
	case action == "" && r.Method == http.MethodDelete,
		action == "json" && r.Method == http.MethodGet,
		action != "" && action != "json" && r.Method == http.MethodPost:
	default:
		return errors.New("endpoint not allowed")
	}
	if err := actionQuery(out.URL.RawQuery, action); err != nil {
		return err
	}
	if action == "attach" {
		if !tcpUpgrade(r.Header) {
			return errors.New("attach requires TCP upgrade")
		}
		out.Header.Set("Connection", "Upgrade")
		out.Header.Set("Upgrade", "tcp")
	}
	id, err := g.sandboxID(r.Context(), m[1])
	if err != nil {
		return err
	}
	// Docker permits mutable names and abbreviated IDs. Bind the operation
	// to the same full ID whose label was inspected.
	out.URL.Path = strings.TrimSuffix(out.URL.Path, path) + "/containers/" + id + m[2]
	return nil
}

// sandboxID resolves the name once and verifies the container's label.
func (g *Guard) sandboxID(ctx context.Context, id string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(id)+"/json", nil)
	resp, err := g.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("inspect: %w", err)
	}
	defer resp.Body.Close()

	var c struct {
		ID     string
		Config struct{ Labels map[string]string }
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&c) != nil {
		return "", errors.New("inspect failed")
	}
	if c.Config.Labels[SandboxLabel] != "1" || !reID.MatchString(c.ID) {
		return "", errors.New("not a sandbox container")
	}
	return c.ID, nil
}

func (g *Guard) allowCreate(r, out *http.Request) error {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return errors.New("invalid create query")
	}
	for k := range q {
		if (k != "name" && k != "platform") || len(q[k]) != 1 {
			return fmt.Errorf("query %q not allowed", k)
		}
	}
	if !reName.MatchString(q.Get("name")) {
		return errors.New("container name must be atscan-<job>")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return errors.New("body too large")
	}
	profile, err := g.policy.createBody(body)
	if err != nil {
		return err
	}
	out.Body = io.NopCloser(bytes.NewReader(profile))
	out.ContentLength = int64(len(profile))
	out.Header.Set("Content-Type", "application/json")
	return nil
}

// forward sends an allowed request to Docker and streams the answer back
// (wait answers when the container exits).
func (g *Guard) forward(w http.ResponseWriter, r *http.Request) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.URL = &url.URL{Scheme: "http", Host: "docker", Path: r.URL.Path, RawQuery: r.URL.RawQuery}
	out.Host = "docker"
	resp, err := g.client.Transport.RoundTrip(out)
	if err != nil {
		http.Error(w, `{"message":"dockerguard: upstream unavailable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush() // wait: Docker answers the headers at once, the body at exit; the CLI starts the container in between
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// hijack proxies an attach: after Docker's answer the connection carries the
// container's stdin and stdout. The client half-closes it once the PDF is
// sent; the half-close is passed on, so Docker still sends the report back.
func (g *Guard) hijack(w http.ResponseWriter, r *http.Request) {
	up, err := net.DialTimeout("unix", g.upstream, 5*time.Second)
	if err != nil {
		http.Error(w, `{"message":"dockerguard: upstream unavailable"}`, http.StatusBadGateway)
		return
	}
	defer up.Close()
	out := r.Clone(r.Context())
	out.URL = &url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery}
	out.Host = "docker"
	out.RequestURI = ""
	if err := out.Write(up); err != nil {
		http.Error(w, `{"message":"dockerguard: upstream write"}`, http.StatusBadGateway)
		return
	}
	upr := bufio.NewReader(up)
	resp, err := http.ReadResponse(upr, out)
	if err != nil {
		http.Error(w, `{"message":"dockerguard: upstream read"}`, http.StatusBadGateway)
		return
	}
	if !acceptedAttach(resp) {
		http.Error(w, "upstream did not switch to the attach protocol", http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no hijack", http.StatusInternalServerError)
		return
	}
	client, cbuf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	// Status line and headers as Docker sent them, then the raw stream.
	fmt.Fprintf(cbuf, "HTTP/1.1 %s\r\n", resp.Status)
	_ = resp.Header.Write(cbuf)
	_, _ = cbuf.WriteString("\r\n")
	if err := cbuf.Flush(); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(up, cbuf) // stdin: the client's buffered bytes, then the connection
		closeWrite(up)
		close(done)
	}()
	_, _ = io.Copy(client, upr) // stdout, until the container ends
	closeWrite(client)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

func acceptedAttach(resp *http.Response) bool {
	return resp.StatusCode == http.StatusSwitchingProtocols && tcpUpgrade(resp.Header)
}

func tcpUpgrade(h http.Header) bool {
	if !strings.EqualFold(h.Get("Upgrade"), "tcp") {
		return false
	}
	for _, line := range h.Values("Connection") {
		for token := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

// A start has no options. In particular only the stream, and ordinary wait,
// removal and inspect flags used by the CLI are part of the runner protocol.
func actionQuery(raw, action string) error {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return errors.New("invalid container query")
	}
	for k, values := range q {
		if len(values) != 1 {
			return errors.New("duplicate container option")
		}
		v := values[0]
		switch action {
		case "attach":
			if slices.Contains([]string{"stream", "stdin", "stdout", "stderr", "logs"}, k) && (v == "1" || v == "0") {
				continue
			}
		case "wait":
			if k == "condition" && slices.Contains([]string{"not-running", "next-exit", "removed"}, v) {
				continue
			}
		case "":
			if (k == "force" || k == "v") && (v == "0" || v == "1") {
				continue
			}
		case "json":
			if k == "size" && v == "0" {
				continue
			}
		case "kill":
			if k == "signal" && slices.Contains([]string{"KILL", "SIGKILL", "9", "TERM", "SIGTERM", "15"}, v) {
				continue
			}
		}
		return errors.New("container option not allowed")
	}
	return nil
}
