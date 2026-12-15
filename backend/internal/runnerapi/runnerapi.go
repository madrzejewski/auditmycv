// Package runnerapi is the protocol between the API (the orchestrator) and
// the runners (the machines that analyze PDFs), in the style of GitLab or
// Gitea runners: runners pull work, the API never connects to them.
//
//	POST /runner/v1/register            registration token -> runner token (once)
//	POST /runner/v1/jobs/request        capabilities -> a job under lease, or 204
//	GET  /runner/v1/jobs/{id}/pdf       the PDF of a leased job
//	POST /runner/v1/jobs/{id}/heartbeat extend the lease
//	POST /runner/v1/jobs/{id}/result    the report (validated again by the API)
//	POST /runner/v1/jobs/{id}/release   give the job back (runner trouble)
//
// Every call but register carries "Authorization: Bearer <runner token>".
// A runner has no database access and no secret but its own token: it is
// the machine that touches hostile files, so it is the least trusted one.
package runnerapi

import "encoding/json"

const Prefix = "/runner/v1"

// Largest budgets the API can assign and the Docker sandbox will accept.
const (
	MaxPages = 50
	MaxChars = 2 << 20
)

type RegisterRequest struct {
	RegistrationToken string            `json:"registration_token"`
	Name              string            `json:"name"`
	Labels            map[string]string `json:"labels"`
}

type RegisterResponse struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

// Capability is one engine version a runner can execute.
type Capability struct {
	Version string `json:"version"`
	Image   string `json:"image"`
	Digest  string `json:"digest"`
}

type JobRequest struct {
	Capabilities []Capability `json:"capabilities"`
	// Antivirus is the scanner this runner applies to every PDF before the
	// sandbox, e.g. "ClamAV 1.4.3" (empty: none). With ANTIVIRUS_REQUIRED,
	// the API gives no job to a runner without one.
	Antivirus string `json:"antivirus,omitempty"`
	// Paused: the runner reports itself (it stays "online") but takes no
	// job, e.g. while its antivirus does not answer.
	Paused bool `json:"paused,omitempty"`
}

type Job struct {
	// The wire name is historical. The identifier changes on each assignment.
	LeaseID       string `json:"run_id"`
	EngineVersion string `json:"engine_version"`
	MaxPages      int    `json:"max_pages"`
	MaxChars      int    `json:"max_chars"`
	LeaseSeconds  int    `json:"lease_seconds"`
}

type Result struct {
	OK          bool            `json:"ok"`
	ErrorCode   string          `json:"error_code,omitempty"`
	Report      json.RawMessage `json:"report,omitempty"`
	ImageDigest string          `json:"image_digest"`
	DurationMS  int             `json:"duration_ms"`
	Antivirus   *Antivirus      `json:"antivirus,omitempty"`
}

// Antivirus is the verdict of the runner's scanner on the job's PDF.
type Antivirus struct {
	Engine     string `json:"engine"`              // "ClamAV 1.4.3"
	Signatures string `json:"signatures"`          // signature database version
	Verdict    string `json:"verdict"`             // clean or infected
	Signature  string `json:"signature,omitempty"` // what was found (infected)
	MS         int    `json:"ms"`
}
