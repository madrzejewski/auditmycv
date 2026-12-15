# Architecture

## The path of a PDF

1. **Upload** (`POST /api/scans`, multipart). The API streams the `file` part, at most `MAX_UPLOAD_BYTES`, with
   no temporary file. It only checks the `%PDF-` header: **the host never parses the PDF**.
2. **Daily limits**: an atomic counter per day (conditional UPSERT), per account or per keyed hash of the IP
   (HMAC, IPv6 grouped by /64). Accounts also share a cap per network, so that creating many accounts does not
   lift it. The limits live in [`backend/internal/api/limits.go`](../backend/internal/api/limits.go).
3. **Storage**: the PDF is encrypted (AES-256-GCM, the scan id as associated data) in `STORAGE_DIR`.
4. **Queue**: a run (`analysis_runs`) is created with the current engine version. The API answers `202` with the
   id; the browser polls `GET /api/scans/{id}` every 1.5 s.
5. **Sandbox**: a **runner** (a separate analysis machine, see [INFRA.md](INFRA.md)) takes the run, downloads the
   PDF and starts **a fresh sandbox** with the image of that engine version:
   - `docker`: a container with `--network none --read-only --cap-drop ALL --user nobody`, limited pids, memory
     and CPU, run by Kata Containers (one micro-VM per container, the SaaS setup) or gVisor (`runsc`). The PDF
     goes in on stdin, the report comes out on stdout;
   - `process` (self-hosting): the analyzer as a child process, inside the runner's container.

   In SaaS mode, the runner first has the PDF scanned by ClamAV (`clamd`, no network): an infected file is never
   opened by a parser (failure `infected`, PDF deleted).
6. **Analysis** (in the sandbox): `pdfinfo` first (encrypted? more than `MAX_PAGES` pages? → refused), then four
   extractors (pdftotext, pdfminer.six and pypdf limited to the first N pages, Apache Tika in a capped JVM), the
   `atscheck` checks, the candidate profile by two parsers (`cvprofile.py`, and OpenResume run as a separate
   program under Node), a 0-100 score and a JSON report. About 7 s per PDF, mostly Java and Node starting up.
7. **Validation**: the host reads at most 2 MiB back, decodes strictly (unknown fields refused), bounds every
   string, removes control and bidi characters, truncates the text to `MAX_CHARS`.
8. **Done**: the report is stored with its engine version. Without an account, **the PDF is deleted**; with an
   account, it stays encrypted next to the report (for "Refresh"). A timeout means a hostile PDF, never retried.
9. **AI** (on demand): one `ai_task` job per action, low concurrency, daily limits and a global token budget (see
   [SECURITY.md](SECURITY.md)).
10. **Retention**: a periodic job (every minute) requeues the runs whose runner vanished, deletes expired scans
    (and their PDFs), stale sessions and tokens, and the PDFs no scan needs any more.

## Technical choices

| Need | Choice | Why |
| --- | --- | --- |
| HTTP router | `net/http` (Go 1.22+ patterns) | methods and path parameters in the standard mux, no dependency |
| CSRF | `http.CrossOriginProtection` (Go 1.25+) | Sec-Fetch-Site / Origin, no token to manage |
| Sessions | `alexedwards/scs` + `pgxstore` | revocable server-side sessions, opaque cookie |
| Passwords | `alexedwards/argon2id` | argon2id with the recommended parameters |
| Database | PostgreSQL + `pgx` | hand-written SQL, no ORM |
| Migrations | `goose` (embedded) | versioned, advisory lock at start-up |
| Job queue | River | in PostgreSQL: transactions, no Redis to run, retries, periodic jobs |
| AI | official `anthropic-sdk-go` | JSON output constrained by a schema |
| Website | static Astro 7, React 19 islands, Tailwind 4, Caddy | content pages without JavaScript (10-15 kB compressed); React (~65 kB gzip) only on the pages with data |

Authentication is not an external provider (Keycloak, Ory, Zitadel…): an email and a session need two proven
libraries, not one more service to secure. If enterprise SSO is ever needed, `internal/auth` is the only package
to replace.

## API

Every error response is `application/problem+json` (RFC 9457) with a stable `code`; the website translates the
code, the `title` is an English fallback.

| Method | Path | Auth | Role |
| --- | --- | --- | --- |
| GET | `/api/config` | – | limits, enabled features |
| GET | `/api/me` | – | user, daily limits and today's usage |
| POST | `/api/auth/signup` | – | sends an email link; set an optional password from the verified account |
| POST | `/api/auth/login` | – | `{email, password}` |
| POST | `/api/auth/magic/request` | – | sends a sign-in link (creates the account if needed) |
| POST | `/api/auth/magic/verify` | – | `{token, kind}` → session in the requesting browser, or `confirm_email` with the recipient; confirm that address in a second POST |
| POST | `/api/auth/logout` · `/password` · `/verify/resend` | session | |
| GET | `/api/captcha` | – | proof-of-work challenge (`X-Captcha` on anonymous uploads, sign-in, sign-up) |
| POST | `/api/scans` | – | upload (anonymous: captcha) |
| GET | `/api/scans` | session | history |
| POST | `/api/me/scans/import` | verified session | import this browser’s anonymous reports into the account named by `confirm_email` |
| GET / DELETE | `/api/scans/{id}` | owner | report / deletion |
| POST | `/api/scans/{id}/ai/cv` | session | AI summary |
| PUT | `/api/scans/{id}/job` | session | `{text}`: job ad and comparison |
| PUT | `/api/scans/{id}/keep` | session | `{keep}` |
| PUT | `/api/scans/{id}/family` | owner | `{family}`: fixes the job family (and the statistics) |
| GET | `/api/stats?source=cv\|job&family=&kind=&limit=` | – | anonymous keyword statistics |
| POST / DELETE | `/api/scans/{id}/share` | session | public link |
| GET | `/api/me/export` · DELETE `/api/me/scans` · DELETE `/api/me` | session | GDPR: export, deletion |
| POST | `/api/scans/{id}/refresh` | session | analyze again with the current engine |
| PUT | `/api/scans/{id}/project` | session | `{project_id}` or `null` |
| GET / POST | `/api/projects` · PATCH / DELETE `/api/projects/{id}` | session | projects |
| GET | `/api/projects/{id}/timeline` · POST `/api/projects/{id}/refresh` | session | timeline, refresh all |
| GET | `/api/engines` | – | engine versions and their tools |
| * | `/api/admin/*` | admin | dashboard (404 for everyone else) |
| * | `/runner/v1/*` | runner token | runner protocol (see `internal/runnerapi`) |
| GET | `/r/{slug}`, `/sitemap-shares.xml` | – | shared reports, in French or English (`?lang=`, else the browser's) |
| GET | `/healthz`, `/readyz`, `/status.json`, `/status/{component}` | – | health and status, see [OBSERVABILITY.md](OBSERVABILITY.md) |

Every request from the website carries `?lang=fr|en`: the API writes emails, AI text and share pages in that
language.

"Owner": the account, or for an anonymous scan the browser holding the `atscan_claim` cookie (only its SHA-256 is
stored). The reports dashboard offers a separate import action that displays and confirms the destination email.
Someone else's private scan answers 404, like a scan that does not exist.

Migration 00002 expires legacy sessions and email links, and clears all saved password hashes. Older releases
allowed passwords to be set before email verification and sessions opened before promotion to change an
administrator’s password. Account holders can sign in with a new email link and choose a new password.
Operators can also restore an administrator’s password with `create-admin`. Accounts, roles and reports are preserved.

## Keywords, job families and statistics

- **Catalogue**: `backend/internal/skills/catalog.txt`, one line per keyword: canonical name, kind, job
  families, variants (case and accent insensitive; `=` for a case-sensitive variant: Go, R…). Synced into the
  `keywords` table when the API starts.
- **Matching**: the text is split into words once (the characters of C++, C#, Node.js, CI/CD stay in the word),
  then every run of 1 to 5 words is looked up in a table: linear time, the longest match wins ("Apache Kafka"
  before "Apache").
- **Family**: each keyword is one point shared between its families, the CV's headline counts three times;
  "other" when too few keywords point somewhere. The user can fix it (`PUT /api/scans/{id}/family`).
- **Statistics**: `document_stats` (documents per source and family) and `keyword_stats` (documents citing each
  keyword, occurrences). A CV is counted once (its first finished analysis), a job ad each time it is pasted;
  fixing the family moves the counters. No column links a statistic to a scan, a user or a text; deleting a
  report does not remove it.

## Parsers and their licenses

| Component | License | How it is used |
| --- | --- | --- |
| atscheck (`analyzer/atscheck`, from the latex-cv-examples repository) | MIT | imported by the analyzer |
| pdfminer.six, pypdf, poppler | MIT, BSD, GPL (command-line tool) | libraries / executable |
| Apache Tika 3.4.0 | Apache-2.0 | `java -jar`, jar checked against its SHA-512 |
| `cvprofile.py` | this project's | written for AuditMyCV, no line taken from OpenResume |
| OpenResume (pinned commit) | AGPL-3.0 | **separate, unmodified program**, run from the command line; the adapter and the bundle are AGPL and published (`openresume-adapter/`) |

OpenResume's own documentation says its parser is designed for single-column resumes in English, and the
project targets the U.S. job market. On French CVs it often misses sections, dates and the phone number (its
patterns are American). The report shows its result next to AuditMyCV's own parser, which knows French and
English headings.

To follow OpenResume: compare `git ls-remote https://github.com/xitanggg/open-resume HEAD` with the commit pinned
in `openresume-adapter/build.sh` (last upstream commit: October 2024).
