"""Shared helpers for the attack tests: an HTTP client with its own cookie jar
(one per simulated person), the captcha solver, checks and the CLI wrapper.

Settings (environment):
  ATSCAN_URL       site with /api proxied (default http://localhost:8083, the dev site)
  ATSCAN_PROD_URL  production-like Caddy, the only one exposing /runner and the
                   site's security headers (default http://localhost:8084)
  CV_PDF           a real CV to upload (default: a small generated one)
  COMPOSE_FILE     the stack under test, for the admin CLI (default compose.dev.yaml;
                   compose.yaml for the self-hosted one, with ATSCAN_URL=http://localhost:8080)
"""
import base64
import hashlib
import http.cookiejar
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

HERE = os.path.dirname(os.path.abspath(__file__))
ATSCAN_DIR = os.path.dirname(os.path.dirname(HERE))
BASE = os.environ.get("ATSCAN_URL", "http://localhost:8083").rstrip("/")
PROD = os.environ.get("ATSCAN_PROD_URL", "http://localhost:8084").rstrip("/")

sys.path.insert(0, HERE)
import mkpdf  # noqa: E402


def _cv_pdf():
    path = os.environ.get("CV_PDF")
    if path:
        with open(path, "rb") as f:
            return f.read()
    return mkpdf.cv()


PDF = _cv_pdf()
results = []


def check(label, got, want=True):
    ok = got == want
    results.append((label, ok))
    print(("PASS " if ok else "FAIL ") + (label if ok else f"{label}: got {got!r}, want {want!r}"), flush=True)
    return ok


def finish():
    failed = [n for n, ok in results if not ok]
    print(f"\n{len(results) - len(failed)}/{len(results)} passed" + (f"; failed: {failed}" if failed else ""))
    sys.exit(1 if failed else 0)


def multipart(data, filename="cv.pdf", terms=True, project=None):
    b = uuid.uuid4().hex
    body = (f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="{filename}"\r\n'
            "Content-Type: application/pdf\r\n\r\n").encode() + data + b"\r\n"
    if terms:
        body += f'--{b}\r\nContent-Disposition: form-data; name="terms"\r\n\r\naccepted\r\n'.encode()
    if project:
        body += f'--{b}\r\nContent-Disposition: form-data; name="project_id"\r\n\r\n{project}\r\n'.encode()
    return body + f"--{b}--\r\n".encode(), f"multipart/form-data; boundary={b}"


def _decode(raw, headers):
    return json.loads(raw) if raw and "json" in headers.get("Content-Type", "") else raw


class Client:
    """One browser: its own cookies, so sessions never leak between actors."""

    def __init__(self, name, base=BASE):
        self.name, self.base = name, base
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))

    def raw(self, method, path, body=None, headers=None, ctype=None):
        """Status, headers and raw body. body: dict (JSON), bytes or None."""
        h = dict(headers or {})
        data = body
        if isinstance(body, (dict, list)):
            data = json.dumps(body).encode()
            h.setdefault("Content-Type", "application/json")
        if ctype:
            h["Content-Type"] = ctype
        r = urllib.request.Request(self.base + path, data=data, method=method, headers=h)
        try:
            with self.op.open(r) as resp:
                return resp.status, resp.headers, resp.read()
        except urllib.error.HTTPError as e:
            return e.code, e.headers, e.read()

    def req(self, method, path, body=None, headers=None, ctype=None):
        st, h, raw = self.raw(method, path, body, headers, ctype)
        return st, _decode(raw, h)

    def cookie(self, name):
        return next((c.value for c in self.jar if c.name == name), None)

    def captcha(self):
        _, c = self.req("GET", "/api/captcha")
        for n in range(c["maxnumber"] + 1):
            if hashlib.sha256((c["salt"] + str(n)).encode()).hexdigest() == c["challenge"]:
                sol = {k: c[k] for k in ("algorithm", "challenge", "salt", "signature")}
                sol["number"] = n
                return base64.b64encode(json.dumps(sol).encode()).decode()
        raise RuntimeError("captcha not solved")

    def upload(self, data=None, filename="cv.pdf", terms=True, project=None):
        body, ctype = multipart(PDF if data is None else data, filename, terms, project)
        return self.req("POST", "/api/scans", body, {"X-Captcha": self.captcha()}, ctype)

    def verified_account(self, email, pw):
        """Prepare a dedicated local Compose fixture. Mailbox verification itself
        is covered by TestAccountProofs with an in-memory test mailbox."""
        if not re.fullmatch(r"sec-[a-z0-9-]+@atscan\.local", email):
            raise ValueError("a local test account is required")
        status, response = self.req("POST", "/api/auth/signup", {"email": email}, {"X-Captcha": self.captcha()})
        if status != 202:
            return status, response
        sql(f"UPDATE users SET email_verified_at = now() WHERE email = '{email}' AND NOT is_admin")
        cli("users", "set-password", email, pw)
        return self.login(email, pw)

    def login(self, email, pw):
        return self.req("POST", "/api/auth/login", {"email": email, "password": pw}, {"X-Captcha": self.captcha()})

    def wait(self, sid, timeout=180):
        """Polls a scan until it is done or failed; returns it."""
        s = None
        for _ in range(timeout):
            st, s = self.req("GET", f"/api/scans/{sid}")
            if st != 200 or s["status"] in ("done", "failed"):
                return s
            time.sleep(1)
        return s


COMPOSE_ENV = {**os.environ, "COMPOSE_FILE": os.environ.get("COMPOSE_FILE", "compose.dev.yaml")}


def cli(*args):
    """Runs an operator command in the api container (docker compose exec api /api ...)."""
    return subprocess.run(["docker", "compose", "exec", "-T", "api", "/api", *args],
                          check=True, capture_output=True, text=True, cwd=ATSCAN_DIR, env=COMPOSE_ENV).stdout


def sql(query):
    return subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "atscan", "-d", "atscan", "-tAc", query],
                          check=True, capture_output=True, text=True, cwd=ATSCAN_DIR, env=COMPOSE_ENV).stdout.strip()
