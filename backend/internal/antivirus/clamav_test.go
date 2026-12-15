package antivirus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClamd answers like clamd on a Unix socket: VERSION and INSTREAM
// (infected when the stream contains "EICAR").
func fakeClamd(t *testing.T) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "clamd.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				cmd, _ := r.ReadString(0)
				switch strings.TrimRight(cmd, "\x00") {
				case "zVERSION":
					c.Write([]byte("ClamAV 1.4.3/27850/Mon Dec  7 08:25:02 2026\x00"))
				case "zINSTREAM":
					var data bytes.Buffer
					for {
						var size [4]byte
						if _, err := io.ReadFull(r, size[:]); err != nil {
							return
						}
						n := binary.BigEndian.Uint32(size[:])
						if n == 0 {
							break
						}
						io.CopyN(&data, r, int64(n))
					}
					if bytes.Contains(data.Bytes(), []byte("EICAR")) {
						c.Write([]byte("stream: Eicar-Test-Signature FOUND\x00"))
					} else {
						c.Write([]byte("stream: OK\x00"))
					}
				}
			}(conn)
		}
	}()
	return "unix://" + sock
}

func TestClamAV(t *testing.T) {
	c, err := New(fakeClamd(t), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	eng, sigs, err := c.Version(ctx)
	if err != nil || eng != "ClamAV 1.4.3" || sigs != "27850" {
		t.Fatalf("version: %q %q %v", eng, sigs, err)
	}
	clean := bytes.Repeat([]byte("%PDF-1.7 clean "), 20000) // several chunks
	if v, err := c.Scan(ctx, clean); err != nil || v.Infected {
		t.Fatalf("clean file: %+v %v", v, err)
	}
	bad := append(bytes.Repeat([]byte("x"), 70000), []byte("EICAR")...)
	if v, err := c.Scan(ctx, bad); err != nil || !v.Infected || v.Signature != "Eicar-Test-Signature" {
		t.Fatalf("infected file: %+v %v", v, err)
	}
}

func TestUnavailable(t *testing.T) {
	c, _ := New("unix:///nonexistent/clamd.sock", time.Second)
	if _, _, err := c.Version(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	if _, err := parseScanReply("INSTREAM size limit exceeded. ERROR"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("an ERROR answer must not pass as clean")
	}
	if _, err := New("http://x", time.Second); err == nil {
		t.Fatal("bad scheme accepted")
	}
}
