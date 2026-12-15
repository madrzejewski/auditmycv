// Package antivirus scans PDFs with ClamAV's daemon (clamd) before they
// reach the analyzer: SaaS mode, on the runner machines.
//
// clamd itself parses the hostile file, so it runs on the runner (the
// untrusted zone), in a container without network; freshclam, which needs
// the network, updates the signatures in a separate container. The runner
// talks to clamd over its Unix socket (or TCP), with the INSTREAM command:
// the file never touches a disk.
package antivirus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// ErrUnavailable means clamd could not be asked: the job goes back to the
// queue (another runner, or this one later), it is not the file's fault.
var ErrUnavailable = errors.New("antivirus: clamd unavailable")

type Verdict struct {
	Infected  bool
	Signature string // what clamd found, e.g. "Eicar-Test-Signature"
}

type ClamAV struct {
	network, address string
	timeout          time.Duration
}

// New parses "unix:///run/clamav/clamd.sock" or "tcp://127.0.0.1:3310".
func New(addr string, timeout time.Duration) (*ClamAV, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return nil, fmt.Errorf("antivirus: CLAMAV_ADDR: %w", err)
	}
	switch u.Scheme {
	case "unix":
		return &ClamAV{network: "unix", address: u.Path, timeout: timeout}, nil
	case "tcp":
		return &ClamAV{network: "tcp", address: u.Host, timeout: timeout}, nil
	}
	return nil, fmt.Errorf("antivirus: CLAMAV_ADDR must be unix:///path or tcp://host:port, got %q", addr)
}

func (c *ClamAV) dial(ctx context.Context) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, c.network, c.address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	deadline := time.Now().Add(c.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	return conn, nil
}

// command sends a one-line command (z-prefixed: NUL-terminated) and reads
// the NUL-terminated answer.
func (c *ClamAV) command(ctx context.Context, cmd string) (string, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("z" + cmd + "\x00")); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return readReply(conn)
}

func readReply(conn net.Conn) (string, error) {
	line, err := bufio.NewReader(conn).ReadString(0)
	if err != nil && line == "" {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return strings.TrimRight(line, "\x00\n"), nil
}

// Version returns the engine ("ClamAV 1.4.3") and the signature database
// version ("27850"), from "ClamAV 1.4.3/27850/Mon Dec  7 08:25:02 2026".
func (c *ClamAV) Version(ctx context.Context) (engine, signatures string, err error) {
	r, err := c.command(ctx, "VERSION")
	if err != nil {
		return "", "", err
	}
	parts := strings.SplitN(r, "/", 3)
	engine = parts[0]
	if len(parts) > 1 {
		signatures = parts[1]
	}
	if !strings.HasPrefix(engine, "ClamAV ") {
		return "", "", fmt.Errorf("%w: unexpected version %q", ErrUnavailable, r)
	}
	return engine, signatures, nil
}

// Scan streams data to clamd (INSTREAM) and returns its verdict.
func (c *ClamAV) Scan(ctx context.Context, data []byte) (Verdict, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return Verdict{}, err
	}
	defer conn.Close()
	var buf bytes.Buffer
	buf.WriteString("zINSTREAM\x00")
	const chunk = 64 << 10
	var size [4]byte
	for off := 0; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		binary.BigEndian.PutUint32(size[:], uint32(end-off))
		buf.Write(size[:])
		buf.Write(data[off:end])
	}
	buf.Write([]byte{0, 0, 0, 0}) // end of stream
	if _, err := conn.Write(buf.Bytes()); err != nil {
		return Verdict{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	reply, err := readReply(conn)
	if err != nil {
		return Verdict{}, err
	}
	return parseScanReply(reply)
}

// parseScanReply reads "stream: OK", "stream: <name> FOUND" or "... ERROR".
func parseScanReply(reply string) (Verdict, error) {
	r := strings.TrimPrefix(reply, "stream: ")
	switch {
	case r == "OK":
		return Verdict{}, nil
	case strings.HasSuffix(r, " FOUND"):
		return Verdict{Infected: true, Signature: strings.TrimSuffix(r, " FOUND")}, nil
	}
	// "INSTREAM size limit exceeded. ERROR", "... ERROR": clamd could not scan.
	return Verdict{}, fmt.Errorf("%w: %s", ErrUnavailable, reply)
}
