// Command dockerguard is the runner's only way to Docker: a proxy on a unix
// socket that lets through the sandbox containers and nothing else (see
// internal/dockerguard).
//
// Settings (environment):
//
//	GUARD_LISTEN    socket for the runner (default /run/atscan-docker/docker.sock)
//	GUARD_UPSTREAM  the real Docker socket (default /var/run/docker.sock)
//	GUARD_IMAGES    engine images a sandbox may use, comma-separated (required)
//	GUARD_MEMORY_MB   maximum sandbox memory (default 512 MiB)
//	GUARD_RUNTIME   runtime every sandbox must use (kata, runsc); empty: default
package main

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"atscan/internal/dockerguard"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("dockerguard", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		c, err := net.DialTimeout("unix", env("GUARD_LISTEN", "/run/atscan-docker/docker.sock"), 3*time.Second)
		if err == nil {
			c.Close()
		}
		return err
	}
	var images []string
	for _, s := range strings.Split(os.Getenv("GUARD_IMAGES"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			images = append(images, s)
		}
	}
	if len(images) == 0 {
		return errors.New("GUARD_IMAGES is required")
	}
	listen := env("GUARD_LISTEN", "/run/atscan-docker/docker.sock")
	_ = os.Remove(listen)
	syscall.Umask(0o077) // the socket: this user only (the runner runs as the same uid)
	ln, err := net.Listen("unix", listen)
	if err != nil {
		return err
	}
	memoryMB, err := strconv.ParseInt(env("GUARD_MEMORY_MB", "512"), 10, 32)
	if err != nil || memoryMB <= 0 {
		return errors.New("invalid GUARD_MEMORY_MB")
	}
	policy := dockerguard.Policy{Images: images, Runtime: os.Getenv("GUARD_RUNTIME"), MemoryBytes: memoryMB << 20}
	srv := &http.Server{
		Handler:           dockerguard.New(env("GUARD_UPSTREAM", "/var/run/docker.sock"), policy, log),
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		_ = srv.Close()
	}()
	log.Info("dockerguard listening", "socket", listen, "images", images, "runtime", policy.Runtime)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
