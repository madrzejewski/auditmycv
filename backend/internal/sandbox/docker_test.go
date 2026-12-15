package sandbox

import (
	"context"
	"os"
	"testing"
	"time"
)

// Integration test: make test-sandbox PDF=path/to/cv.pdf
func TestDockerRunner(t *testing.T) {
	if os.Getenv("ATSCAN_DOCKER_IT") == "" {
		t.Skip("set ATSCAN_DOCKER_IT=1 (needs docker and the atscan-analyzer image)")
	}
	pdf, err := os.ReadFile(os.Getenv("ATSCAN_TEST_PDF"))
	if err != nil {
		t.Fatal(err)
	}
	r := &Docker{cfg: Config{DockerBin: "docker", Timeout: 60 * time.Second, MemoryMB: 512}}
	job := Job{ID: "00000000-0000-4000-8000-000000000001", Image: "atscan-analyzer:latest", PDF: pdf,
		Limits: Limits{MaxPages: 10, MaxChars: 60000}}
	rep, err := r.Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Pages < 1 || len(rep.Findings) == 0 || rep.Text == "" || rep.Engine.Version == "" {
		t.Fatalf("unexpected report: ok=%v pages=%d findings=%d", rep.OK, rep.Pages, len(rep.Findings))
	}
	job.ID, job.PDF = "00000000-0000-4000-8000-000000000002", []byte("%PDF-1.7 garbage that is not a pdf at all, really not")
	if _, err := r.Run(context.Background(), job); err != nil {
		t.Fatal(err)
	}
}
