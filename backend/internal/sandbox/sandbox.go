// Package sandbox runs the PDF analyzer on one file, in a throwaway,
// isolated environment, and returns its validated report.
//
// One PDF = one sandbox: created for the file, destroyed after it. The
// analyzer sees no network, no host file, no other PDF, and gets a fixed
// budget of CPU, memory, processes and time. Two drivers:
//
//   - docker: a hardened container (no network, read-only root, no
//     capabilities, seccomp, pids/memory limits, nobody user), ideally with
//     the gVisor runtime (runsc), or Kata Containers (each container in its
//     own micro-VM). Kata is the SaaS choice when the host has KVM.
//   - process: the analyzer as a child process of the runner, in the
//     runner's container. Self-hosting only (docker compose up): no
//     isolation beyond the analyzer's own limits.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"atscan/internal/report"
)

// Config selects and sets up a driver (runner settings, see cmd/runner).
type Config struct {
	Driver   string // "docker" (gVisor, Kata or runc) or "process" (self-hosting)
	Timeout  time.Duration
	MemoryMB int

	// docker driver
	DockerBin string
	Runtime   string // "runsc" (gVisor), "kata" (Kata Containers); "" = default runtime

	// process driver: the analyzer command line (default: the all-in-one image's)
	Command string
}

// Limits passed to the analyzer, enforced inside the sandbox.
type Limits struct {
	MaxPages int
	MaxChars int
}

// Job is one PDF to analyze with one engine version.
type Job struct {
	ID     string // the run id: names the sandbox
	Image  string // engine image (docker driver)
	PDF    []byte
	Limits Limits
}

type Runner interface {
	// Run analyzes the job's PDF in a fresh sandbox, destroyed afterwards.
	Run(ctx context.Context, job Job) (*report.Report, error)
}

// ErrTimeout means the analyzer did not finish in time: the PDF is treated
// as hostile (decompression bombs and parser loops look like this).
var ErrTimeout = errors.New("sandbox: timeout")

// ErrTooComplex means the analyzer was killed by the sandbox's memory limit
// (exit 137 without a report): the PDF is hostile or too heavy. Final, like
// a timeout; running it again elsewhere would only burn more workers.
var ErrTooComplex = errors.New("sandbox: killed (memory)")

func New(cfg Config) (Runner, error) {
	switch cfg.Driver {
	case "docker":
		return &Docker{cfg: cfg}, nil
	case "process":
		cmd := strings.Fields(cfg.Command)
		if len(cmd) == 0 {
			cmd = DefaultProcessCommand
		}
		return &Process{Command: cmd, Timeout: cfg.Timeout}, nil
	}
	return nil, fmt.Errorf("sandbox: unknown driver %q", cfg.Driver)
}
