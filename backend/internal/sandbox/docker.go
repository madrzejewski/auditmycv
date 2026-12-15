package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"atscan/internal/report"
)

// Docker runs the analyzer in a one-shot container. The PDF is written to
// its stdin and the report read from its stdout: no volume, no bind mount,
// nothing of the host's file system is visible inside.
type Docker struct {
	cfg Config
}

func (d *Docker) args(name string, job Job) []string {
	mem := strconv.Itoa(d.cfg.MemoryMB) + "m"
	args := []string{
		"run", "--rm", "-i", "--name", name,
		"--network", "none", // no network at all
		"--read-only", // immutable root file system
		"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=64m",
		"--cap-drop", "ALL", // no Linux capabilities
		"--security-opt", "no-new-privileges:true", // no setuid escalation
		"--user", "65534:65534", // nobody
		"--pids-limit", "64", // no fork bombs
		"--memory", mem, "--memory-swap", mem, // no swap
		"--cpus", "1",
		"--ulimit", "nofile=256:256",
		"--ulimit", "fsize=67108864:67108864", // 64 MiB per written file
		"--ulimit", "core=0",
		"--ipc", "none",
		"--log-driver", "none", // the PDF's text must not end up in Docker logs
		"--stop-timeout", "1",
		"--label", "org.atscan.sandbox=1", // the only containers dockerguard lets the runner touch
		"-e", "ATSCAN_MAX_PAGES=" + strconv.Itoa(job.Limits.MaxPages),
		"-e", "ATSCAN_MAX_CHARS=" + strconv.Itoa(job.Limits.MaxChars),
	}
	if d.cfg.Runtime != "" {
		args = append(args, "--runtime", d.cfg.Runtime) // runsc: gVisor's user-space kernel
	}
	return append(args, job.Image)
}

func (d *Docker) Run(ctx context.Context, job Job) (*report.Report, error) {
	if job.Image == "" || strings.HasPrefix(job.Image, "-") {
		return nil, errors.New("sandbox: invalid image")
	}
	name := "atscan-" + job.ID
	ctx, cancel := context.WithTimeout(ctx, d.cfg.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, d.cfg.DockerBin, d.args(name, job)...)
	// Killing the docker CLI does not stop the container: remove it instead.
	cmd.Cancel = func() error {
		_ = exec.Command(d.cfg.DockerBin, "rm", "-f", name).Run()
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = bytes.NewReader(job.PDF)
	var stdout limitedBuffer
	stdout.max = report.MaxReportBytes
	var stderr limitedBuffer
	stderr.max = 4096
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, ErrTimeout
	}
	var exit *exec.ExitError
	if err != nil && stdout.Len() == 0 && errors.As(err, &exit) && exit.ExitCode() == 137 {
		return nil, ErrTooComplex
	}
	if err != nil && stdout.Len() == 0 {
		return nil, fmt.Errorf("sandbox: docker: %w: %s", err, stderr.String())
	}
	if stdout.overflow {
		return nil, errors.New("sandbox: report too large")
	}
	return report.Parse(&stdout.Buffer, job.Limits.MaxChars)
}

// limitedBuffer keeps the first max bytes and drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	max      int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.max - b.Len()
	if room <= 0 {
		b.overflow = b.overflow || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		b.overflow = true
		b.Buffer.Write(p[:room])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

var _ io.Writer = (*limitedBuffer)(nil)
