package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"atscan/internal/report"
)

// Process runs the analyzer as a child process of the runner, inside the
// runner's own container (the all-in-one image of docker compose). It is
// the self-hosting driver: no Docker socket, no micro-VM, no per-PDF
// container. What remains is the analyzer's own protection (extractors in
// child processes with memory and CPU caps, a global deadline), the timeout
// below, and whatever the runner's container gets (read-only root, no
// capabilities, memory limit). Fine for one's own CVs; not for files from
// strangers: use the docker driver (gVisor or Kata) for that.
type Process struct {
	Command []string // the analyzer command line
	Timeout time.Duration
}

// DefaultProcessCommand is the analyzer in the all-in-one image.
var DefaultProcessCommand = []string{"/opt/venv/bin/python3", "-B", "/opt/atscan/atscan_analyzer.py"}

func (p *Process) Run(ctx context.Context, job Job) (*report.Report, error) {
	if len(p.Command) == 0 {
		return nil, errors.New("sandbox: no analyzer command")
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Command[0], p.Command[1:]...)
	// Own process group: a timeout kills the analyzer and every extractor it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	// Own the whole temporary tree in the parent so cancellation also removes
	// work files left by a killed analyzer or extractor.
	work, err := os.MkdirTemp("", "atscan-job-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	cmd.Dir = work
	cmd.Env = []string{
		"PATH=/opt/venv/bin:/usr/bin:/bin", "HOME=" + work, "TMPDIR=" + work, "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1",
		"ATSCAN_MAX_PAGES=" + strconv.Itoa(job.Limits.MaxPages),
		"ATSCAN_MAX_CHARS=" + strconv.Itoa(job.Limits.MaxChars),
	}
	cmd.Stdin = bytes.NewReader(job.PDF)
	var stdout limitedBuffer
	stdout.max = report.MaxReportBytes
	var stderr limitedBuffer
	stderr.max = 4096
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, ErrTimeout
	}
	var exit *exec.ExitError
	if err != nil && stdout.Len() == 0 && errors.As(err, &exit) {
		// Killed from outside (the container's OOM killer): a hostile PDF.
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL {
			return nil, ErrTooComplex
		}
	}
	if err != nil && stdout.Len() == 0 {
		return nil, fmt.Errorf("sandbox: process: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.overflow {
		return nil, errors.New("sandbox: report too large")
	}
	return report.Parse(&stdout.Buffer, job.Limits.MaxChars)
}
