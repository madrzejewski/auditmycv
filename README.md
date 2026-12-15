# AuditMyCV

**See your CV the way recruitment software reads it.** Drop a PDF, get the text that an applicant tracking
system (ATS) actually extracts from it, the candidate profile it would fill in, what goes wrong (icons, columns
read in the wrong order, detached dates, missing contact details…) and how to fix it. Free and open source.

I built AuditMyCV mainly to try [Claude Code](https://claude.com/product/claude-code) on a real project.
I also used [Codex in ChatGPT](https://openai.com/codex/) during development. I’m sharing the tool as is,
without warranty, in the hope that it helps you spot problems in your own CV.

[Try AuditMyCV online](https://auditmycv.com/). I host the public site at home and can’t guarantee its uptime.

Most companies filter applications with an ATS before a human reads them. A CV that looks perfect in a PDF
viewer can come out as scrambled text: the skills column mixed into the experience, the dates lost, the phone
number turned into symbols. AuditMyCV shows you that text, with four different PDF extractors and two parsers,
so you can fix the CV before you send it.

## Quick start

You need [Docker](https://docs.docker.com/get-docker/) with the compose plugin, or
[Podman](https://podman.io/) with `podman compose`. Nothing else: no key, no account, no configuration.

```bash
git clone https://github.com/madrzejewski/auditmycv.git
cd auditmycv
docker compose up -d
```

Then open **http://localhost:8080** and drop a PDF. With Podman, run `podman compose up -d` instead (tested
with Podman 5.7 and podman-compose 1.5; Podman runs the health checks through systemd, as on any Linux desktop
or server and in `podman machine`).

The first start builds the images (about 10 minutes, mostly the analysis engine: Java, Node and the PDF tools);
the next ones take seconds. To stop: `docker compose down` (your reports stay in Docker volumes; `docker compose
down -v` deletes everything).

## What you get

- **The text each tool reads**: one tab per extractor (pdftotext, also in layout mode, pdfminer.six, pypdf,
  Apache Tika), so you see where they disagree.
- **The candidate profile an ATS would fill in**, by two parsers: AuditMyCV's own (French and English section
  titles) and [OpenResume](https://github.com/xitanggg/open-resume)'s, unmodified. Plus the regular expressions a
  classic ATS runs on raw text: emails, phones, links, periods and years of experience, degrees, languages and
  levels, driving licence, personal data.
- **Findings with a fix**: icons extracted as gibberish, ligatures, columns read in the wrong order, bullets
  detached from their text, dates in several formats, missing sections, too many pages…
- **Writing advice** taken from what recruiters say they look at: quantified results, action verbs, length for
  the experience, headline, summary, language levels, reverse chronological order, personal data, photo, empty
  phrases.
- **Keywords** recognized in a catalogue of about 400 skills, technologies, methods and languages, with their
  spelling variants, and the job family they point to.
- **With an account** (free, just an email): keep your reports, group the versions of a CV in a **project** and
  see what each version fixed, **share** a report with a public link (contact details removed).
- **With an Anthropic API key** (optional): an AI summary of the CV and a comparison with a job ad you paste,
  protected against prompt injection.
- **The website in French and English**, including the findings, the advice, the error messages and the emails.

### Languages of the CVs

AuditMyCV is tested with **French and English CVs**. Other languages have not been tested: the extraction and
most findings do not depend on the language, so they may work, or not (the section titles, the dates and the
writing advice expect French or English).

OpenResume's parser is designed for single-column resumes in English, for the U.S. job market (its own
documentation says so). On French CVs it usually finds no experience, education or skills at all, where
AuditMyCV's parser finds them: the report shows both, which is a fair picture of what a simple ATS does with a
French CV.

## Settings (optional)

Everything works without configuration. To change something, create a `.env` file next to `compose.yaml` (see
[.env.example](.env.example) for every setting):

| Setting | What it does |
| --- | --- |
| `PORT=8080` | the port of the website on your machine |
| `BIND_ADDRESS=127.0.0.1` | the interface on which Compose serves HTTP. The default limits access to your machine. |
| `PUBLIC_URL=http://localhost:8080` | the address you open (used in links and emails) |
| `ANTHROPIC_API_KEY=…` | turns on the AI summary and the comparison with a job ad |
| `SMTP_HOST`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | delivers sign-in links by email. Production requires an SMTP host. For local development without SMTP, read the link with `docker compose logs api`. |

Then `docker compose up -d` again. An admin account (dashboard at `/en/admin`):

```bash
docker compose exec api /api create-admin you@example.com
```

Options: `docker compose --profile monitoring up -d` adds Prometheus (:9090) and Grafana (:3000), on localhost
only; `--profile antivirus` adds ClamAV (see [compose/antivirus.yaml](compose/antivirus.yaml)).

**Reduced isolation, on purpose.** On your machine, the analyzer runs inside the runner's container (the
`process` driver: one hardened container, no Docker socket, no micro-VM per PDF), and the daily limits are lifted.
That is fine for your own CVs. To open the service to the public, deploy the SaaS mode below.

## How it works

```
browser ──► Caddy (static Astro site, web/) ──► Go API ──► PostgreSQL (data, analysis queue, statistics)
                                                  │              │
                                                  │        Go worker ──► Claude (AI), housekeeping
                                                  │
                                                  └── /runner/* ◄── runners (pull) ──► 1 PDF = 1 sandbox
```

1. The API stores the PDF encrypted and queues an analysis. It never parses the PDF itself.
2. A **runner** pulls the job and runs the **analysis engine** (`analyzer/`, Python) on the PDF in a sandbox:
   four extractors, the checks, two parsers, a score and a JSON report.
3. The API validates the report strictly and the website shows it, in the reader's language.

The control plane (API, worker, database) and the data plane (runners) are separate: the machines that open the
PDFs have no database access and no secrets. Details: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Development

You need Docker, and Go 1.27 and Node 24 to work outside containers. Or open the folder in VS Code and choose
**Reopen in Container** (or open it in GitHub Codespaces): [.devcontainer/](.devcontainer/devcontainer.json)
brings Go, Node, Python, Docker, golangci-lint, staticcheck and govulncheck, the website's dependencies and a
`.env`, and VS Code suggests the project's extensions ([.vscode/extensions.json](.vscode/extensions.json)).

```bash
make env         # a .env with random keys
make dev         # the engine image, then the development stack (compose.dev.yaml)
```

Open http://localhost:8083: the Astro site reloads on change ([web/README.md](web/README.md)). In development the
runner uses the `docker` sandbox driver (one hardened container per PDF, through the Docker socket). The
production build of the site, served by Caddy: `docker compose -f compose.dev.yaml --profile prod up -d --build
site` (http://localhost:8084).

Tests:

- `make test` runs Go vet, the Go tests, the analyzer and release-script tests. Set `TEST_DATABASE_URL` to a disposable PostgreSQL instance with database creation rights to include migration and account tests.
- `make web` runs the web tests and builds the static site in Docker.
- `make test-sandbox PDF=cv.pdf`: the real analysis container on one of your CVs;
- `make test-security`: OWASP attacks against the development stack ([tests/security](tests/security/README.md)).

The Go code is checked with `gofmt`, `go vet`, `staticcheck`, `golangci-lint` ([backend/.golangci.yml](backend/.golangci.yml))
and `govulncheck`; the website with `astro check` and TypeScript in strict mode.

## SaaS mode: deploy for the public with Ansible

For a public service, [ansible/](ansible/) deploys:

- the **control plane** behind Caddy (automatic TLS): website, API, worker, PostgreSQL;
- one or more **runners**, each on its own VM, each PDF in its own **micro-VM** (Kata Containers; gVisor on hosts
  without KVM). Runners only call out: one can run at home, for example on Proxmox behind a WireGuard tunnel
  ([docs/INFRA.md](docs/INFRA.md#a-runner-at-home-proxmox-wireguard));
- **ClamAV** on every runner: each PDF is scanned for known malware before any parser opens it (an "Antivirus
  scan" step appears while processing);
- **monitoring**: Prometheus, Alertmanager, Grafana with a ready dashboard, blackbox probes of the public site,
  and public health and status pages (`/healthz`, `/status.json`, `/en/status`) for any external uptime monitor.

In this mode the daily limits apply: 10 analyses a day without an account, 50 with one, 20 AI analyses (verified
email) and per-network caps ([backend/internal/api/limits.go](backend/internal/api/limits.go)).

GitHub Actions publishes versioned images to GHCR. Follow the [release instructions](docs/INFRA.md#publishing-from-github)
and the [production upgrade procedure](docs/INFRA.md#upgrading-an-existing-installation) to deploy them.

See also [docs/INFRA.md](docs/INFRA.md) (architecture, runners, engine versions, Ansible),
[docs/SECURITY.md](docs/SECURITY.md) (threat model, sandbox, AI, production checklist) and
[docs/OBSERVABILITY.md](docs/OBSERVABILITY.md) (health, status page, metrics, alerts).

## Administration

- **Dashboard** at `/admin` (accounts with the admin flag only; `/api/admin/*` answers 404 to everyone else):
  analysis queue (stuck, failed, the engine's raw report for debugging, requeue, cancel), runners and their
  statistics (enable, disable), accounts ("log in as", sign-in link for a lost password, change the email or the
  password, sign out everywhere, GDPR export, deletion with the data), filterable audit log, background jobs,
  purge button. Admin accounts themselves are managed from the command line only.
- **Audit log** (`audit_log` table): sign-ins, failed sign-ins, uploads (with the acceptance of the terms),
  deletions, shares, AI requests, exports and every admin action, with the IP address and the browser. Kept one
  year, purged automatically; it outlives the account's deletion.
- **Command line**, for heavy or sensitive operations (each action is logged, author `cli:…`):

```bash
# development stack: docker compose -f compose.dev.yaml exec …; production: docker exec atscan-api /api …
docker compose exec api /api users list|show|export|delete|set-email|set-password|revoke …
docker compose exec api /api runs list [stuck]|requeue ID|cancel ID|requeue-stuck [MINUTES]
docker compose exec api /api purge
docker compose exec api /api audit -user EMAIL -ip IP -action PREFIX
```

## Repository layout

```
backend/
  cmd/api, cmd/worker       control plane: HTTP API and admin commands; background jobs (AI, housekeeping)
  cmd/runner                the analysis machines' agent (register, run, start, healthcheck)
  internal/api              HTTP handlers, daily limits, share pages (html/template), status page
  internal/auth             sessions (scs + PostgreSQL), argon2id, magic links
  internal/httpx            JSON, RFC 9457 errors, client IP, rate limit, security headers
  internal/store            PostgreSQL (pgx), goose migrations + River
  internal/storage          encrypted PDFs (AES-256-GCM) while they wait for analysis
  internal/sandbox          drivers: docker (gVisor, Kata) and process (self-hosting)
  internal/antivirus        clamd client (INSTREAM): each PDF goes through ClamAV before the sandbox (SaaS)
  internal/metrics          Prometheus metrics and /healthz of each binary
  internal/report           strict validation of the sandbox output, findings in French and English
  internal/ai               Claude: prompt injection guards, structured output, budget
  internal/match, skills    keyword catalogue, job families, coverage of a job ad
  internal/jobargs, jobs    River jobs and their workers
  internal/runnerapi        API ↔ runner protocol; internal/runner: the agent
  internal/timeline         differences between two versions of a CV
analyzer/                   the program run in the sandbox (atscheck's checks, + Tika, + cvprofile.py)
openresume-adapter/         OpenResume's parser, unmodified, run as a separate program (AGPL-3.0, see its README)
web/                        the website: Astro 7 (static pages) + React 19 islands + Tailwind 4, served by Caddy
compose.yaml                self-hosting (docker compose up); compose.dev.yaml: development
compose/                    optional profiles: monitoring (Prometheus, Grafana), antivirus (ClamAV)
monitoring/                 alert rules, Prometheus configuration, Grafana dashboard
ansible/                    roles and playbooks: control, runners (Kata, ClamAV), monitoring, registry, engine
tests/security/             OWASP attacks to replay against a local stack
docs/                       ARCHITECTURE, INFRA, SECURITY, SECURITY_AUDIT, OBSERVABILITY
.devcontainer/, .vscode/    development container and the editor's suggested extensions and settings
```

## Project origins

Readers of my guide *Writing your CV in LaTeX with moderncv* wanted to know how recruitment software would
read their PDFs. AuditMyCV grew out of the readability checks that accompanied the templates.
[English article](https://madrzejewski.com/en/articles/elegant-cv-latex-moderncv/) · [Article en français](https://madrzejewski.com/articles/creer-cv-elegant-latex-moderncv/) · [Original checks](analyzer/atscheck)

By [Alexis Madrzejewski](https://madrzejewski.com).

## License

AuditMyCV is released under the MIT license ([LICENSE](LICENSE)), except
[openresume-adapter/](openresume-adapter/), which wraps OpenResume and is under the AGPL-3.0 like it. Third-party
tools keep their own licenses (see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md#parsers-and-their-licenses)).
