// Command api serves the HTTP API, the share pages and the frontend.
//
//	api                                  serve
//	api create-admin EMAIL [PASSWORD|-]  create or update an admin account
//	                                     (no daily limits, email verified);
//	                                     "-" reads the password from stdin (keeps it
//	                                     off command lines); a random one is printed
//	                                     if none is given
//	api healthcheck                      container health check (GET /healthz)
//	api engine publish VERSION IMAGE [CHANGELOG]   publish an analysis engine version
//	api engine retire VERSION                      no new analyses with it
//	api engine list
//	api runners list | enable NAME | disable NAME
//	api queue                                      analyses of the last 24 hours, by status
//	api users | runs | purge | audit …             accounts, queue and maintenance (see ops.go)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"atscan/internal/api"
	"atscan/internal/auth"
	"atscan/internal/config"
	"atscan/internal/mail"
	"atscan/internal/metrics"
	"atscan/internal/skills"
	"atscan/internal/storage"
	"atscan/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 {
		var err error
		switch os.Args[1] {
		case "create-admin":
			err = createAdmin(os.Args[2:])
		case "healthcheck":
			err = metrics.Probe(envOr("HTTP_ADDR", ":8080"), "/healthz")
		case "engine", "runners", "queue":
			err = admin(os.Args[1:])
		case "users", "runs", "purge", "audit":
			err = runOps(os.Args[1:])
		default:
			err = fmt.Errorf("unknown command %q", os.Args[1])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, os.Args[1]+":", err)
			os.Exit(1)
		}
		return
	}
	if err := run(log); err != nil {
		log.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func createAdmin(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: api create-admin EMAIL [PASSWORD]")
	}
	email, err := auth.NormalizeEmail(args[0])
	if err != nil {
		return err
	}
	password := auth.RandomToken()[:20]
	if len(args) == 2 {
		password = args[1]
	}
	if password == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1024))
		if err != nil {
			return err
		}
		if password = strings.TrimRight(string(b), "\r\n"); len(password) < 12 {
			return errors.New("password from stdin: at least 12 characters")
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, cfg.Limits.Retention); err != nil {
		return err
	}
	changed, err := auth.EnsureAdmin(ctx, st, email, password)
	if err != nil {
		return err
	}
	if changed {
		fmt.Printf("admin updated: %s\n", email)
	} else {
		fmt.Printf("admin unchanged: %s\n", email)
	}
	if len(args) == 1 {
		fmt.Printf("password:    %s\n", password)
	}
	return nil
}

// admin runs the operator commands (engines, runners, queue).
func admin(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, cfg.Limits.Retention); err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch arg(0) + " " + arg(1) {
	case "engine publish":
		if arg(2) == "" || arg(3) == "" {
			return errors.New("usage: engine publish VERSION IMAGE [CHANGELOG]")
		}
		if err := st.PublishEngine(ctx, arg(2), arg(3), strings.Join(args[min(4, len(args)):], " ")); err != nil {
			return err
		}
		fmt.Println("published engine", arg(2), arg(3))
		return nil
	case "engine retire":
		return st.RetireEngine(ctx, arg(2))
	case "engine list":
		list, err := st.ListEngines(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(list)
	case "runners list":
		list, err := st.ListRunners(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(list)
	case "runners enable", "runners disable":
		return st.SetRunnerEnabled(ctx, arg(2), arg(1) == "enable")
	case "queue ":
		stats, err := st.QueueStats(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(stats)
	}
	return errors.New("usage: engine publish|retire|list, runners list|enable|disable, queue")
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	sender, err := mail.New(cfg, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, cfg.Limits.Retention); err != nil {
		return err
	}
	// The keyword catalogue lives in the code (internal/skills/catalog.txt):
	// the database copy is what the statistics reference.
	if err := st.SyncKeywords(ctx, skills.Default().Keywords); err != nil {
		return fmt.Errorf("sync keywords: %w", err)
	}
	files, err := storage.New(cfg.StorageDir, cfg.StorageKey)
	if err != nil {
		return err
	}
	// Insert-only River client: the API queues jobs, the worker runs them.
	queue, err := river.NewClient[pgx.Tx](riverpgxv5.New(st.Pool), &river.Config{Logger: log})
	if err != nil {
		return err
	}

	srv := api.New(api.Deps{
		Cfg: cfg, Store: st, Files: files, Auth: auth.New(st, cfg.Prod()),
		Queue: queue, Mail: sender, Log: log,
	}).HTTPServer()

	metrics.Build("api")
	metrics.RegisterAPI()
	metrics.Serve(ctx, cfg.MetricsAddr, st.Ping, log)

	errc := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTPAddr, "ai", cfg.AIEnabled())
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
