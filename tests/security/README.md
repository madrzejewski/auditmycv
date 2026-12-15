# Security tests

The attack scripts of the OWASP audit ([docs/SECURITY_AUDIT.md](../../docs/SECURITY_AUDIT.md)), to replay against a
**local** stack started with `docker compose` (standard Python 3, no dependency). Each script creates its own
test accounts (`sec-…@atscan.local`) and deletes them at the end, and exits with code 1 at the first failure.

| Script | What it checks |
|---|---|
| `test_attacks.py` | OWASP Top 10: authentication (enumeration, brute force, lockout, session fixation, revocation), IDOR, CSRF, headers, injections, upload, booby-trapped PDF end to end |
| `test_access.py` | Access control: anonymous link, attaching to an account, private reports, sharing, projects |
| `test_admin.py` | Admin area: closed to others, "log in as", account operations, audit log |
| `test_injection.py` | Prompt injection on the AI analysis. **Makes a real (paid) call to the model**: only runs with `ATSCAN_ALLOW_AI=1` |
| `mkpdf.py` | Generates the booby-trapped PDFs (decompression bomb, nesting, huge text, regex trap, 500 pages, loop, JavaScript, random bytes, injection) |

```bash
make test-security
```

```bash
cd tests/security && ATSCAN_ALLOW_AI=1 python3 test_injection.py
```

```bash
python3 tests/security/mkpdf.py /tmp/booby-trapped
```

Settings, through environment variables:

- `ATSCAN_URL`: the site with `/api` (default `http://localhost:8083`, the development site);
- `ATSCAN_PROD_URL`: the production Caddy, the only one exposing `/runner` and the site's headers (default
  `http://localhost:8084`);
- `CV_PDF`: a real CV to upload (default: a small generated CV);
- `COMPOSE_FILE`: the stack the admin commands go to (default `compose.dev.yaml`; for the self-hosted stack,
  `COMPOSE_FILE=compose.yaml ATSCAN_URL=http://localhost:8080`, without `test_attacks.py`, which also targets the
  production Caddy on 8084).

`test_attacks.py` triggers the rate limits on purpose (sign-in, captcha, account lockout): wait about ten minutes
between two runs, or restart the API. Account fixtures use the local Compose database and API administrator
command. The dedicated Go integration test uses a test mailbox and a fresh PostgreSQL database to check the
signup, email confirmation, report import and revocation flows. It runs with `TEST_DATABASE_URL` set to a
disposable PostgreSQL instance whose role can create databases (`go test ./internal/api -run TestAccountProofs`
from `backend`).

Never run them against production: they create accounts, upload booby-trapped PDFs and block IP addresses.
