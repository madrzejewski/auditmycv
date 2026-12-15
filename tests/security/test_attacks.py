"""OWASP Top 10 attacks against a running stack: authentication (A07), access
control and IDOR (A01), CSRF and headers (A05), injection and upload (A03),
and one hostile PDF through the whole pipeline. Test accounts only, deleted
at the end. Run once per ~10 minutes: it trips the rate limits on purpose."""
import secrets
import statistics
import time
import uuid

import mkpdf
from lib import PROD, Client, check, finish

tag = secrets.token_hex(3)
X, Y, Anon = Client("X"), Client("Y"), Client("anon")
ex, ey = f"sec-x-{tag}@atscan.local", f"sec-y-{tag}@atscan.local"
px, py = secrets.token_urlsafe(16), secrets.token_urlsafe(16)


def session_cookie(headers):
    return next((v for v in headers.get_all("Set-Cookie") or [] if v.startswith("atscan_session=")), "")


try:
    print("== A07 authentication ==")
    st, _, _ = X.raw("POST", "/api/auth/signup", {"email": ex, "password": px}, {"X-Captcha": X.captcha()})
    check("signup", st, 201)
    _, h, _ = Client("c").raw("POST", "/api/auth/login", {"email": ex, "password": px}, {"X-Captcha": X.captcha()})
    sess = session_cookie(h)
    check("session cookie HttpOnly + SameSite=Lax", "HttpOnly" in sess and "SameSite=Lax" in sess)
    Y.signup(ey, py)

    times, codes = {"known": [], "unknown": []}, set()
    for i in range(3):
        for kind, e in (("known", ex), ("unknown", f"nobody-{tag}-{i}@atscan.local")):
            c = Client("z")
            t0 = time.time()
            codes.add(c.login(e, "wrong-password-123")[0])
            times[kind].append(time.time() - t0)
    check("login: same answer for an unknown account and a wrong password", codes, {401})
    d = abs(statistics.median(times["known"]) - statistics.median(times["unknown"]))
    check(f"login: no timing oracle ({d * 1000:.0f} ms < 150 ms)", d < 0.15)
    check("signup with an existing email does not reveal it",
          Anon.req("POST", "/api/auth/signup", {"email": ex, "password": "x" * 12}, {"X-Captcha": Anon.captcha()})[0], 202)

    codes = [Anon.raw("POST", "/api/auth/login", {"email": ex, "password": "bad-password-x"}, {"X-Captcha": "x"})[0]
             for _ in range(14)]
    check("login without a valid captcha refused", 403 in codes)
    codes = [Client(f"bf{i}").login(ey, "wrong-password-zz")[0] for i in range(12)]
    check("account locked after 10 failures (distributed brute force)", codes[-1], 429)
    check("right password refused while locked", Client("ok").login(ey, py)[0], 429)

    F = Client("F")
    F.req("GET", "/api/me")
    before = F.cookie("atscan_session")
    time.sleep(1)
    F.login(ex, px)
    stolen = F.cookie("atscan_session")
    check("session token renewed at login (no fixation)", before != stolen)
    F.req("POST", "/api/auth/logout")
    check("old session cookie useless after logout",
          Anon.req("GET", "/api/me", headers={"Cookie": f"atscan_session={stolen}"})[1]["user"], None)

    G = Client("G")
    G.login(ex, px)
    px = secrets.token_urlsafe(16)
    X.req("POST", "/api/auth/password", {"password": px})
    check("password change: other sessions logged out", G.req("GET", "/api/me")[1]["user"], None)
    check("password change: current session kept", X.req("GET", "/api/me")[1]["user"] is not None)
    check("magic token brute force rejected", Anon.req("POST", "/api/auth/magic/verify", {"token": "A" * 43})[0], 400)
    check("weak password refused", X.req("POST", "/api/auth/password", {"password": "short"})[0], 400)

    print("== A01 access control / IDOR ==")
    sx = X.upload()[1]["id"]
    X.wait(sx)
    pY = Y.req("POST", "/api/projects", {"name": "Y project"})[1]["id"]
    pX = X.req("POST", "/api/projects", {"name": "X project"})[1]["id"]
    check("X cannot move its scan into Y's project", X.req("PUT", f"/api/scans/{sx}/project", {"project_id": pY})[0], 404)
    check("Y cannot move X's scan", Y.req("PUT", f"/api/scans/{sx}/project", {"project_id": pY})[0], 404)
    check("Y cannot rename X's project", Y.req("PATCH", f"/api/projects/{pX}", {"name": "pwned"})[0], 404)
    check("Y cannot delete X's project", Y.req("DELETE", f"/api/projects/{pX}")[0], 404)
    check("Y cannot refresh X's project", Y.req("POST", f"/api/projects/{pX}/refresh")[0], 404)
    check("Y cannot refresh X's scan", Y.req("POST", f"/api/scans/{sx}/refresh")[0], 404)
    check("Y cannot run the AI on X's scan", Y.req("POST", f"/api/scans/{sx}/ai/cv")[0] in (403, 404))
    check("Y cannot paste a job ad on X's scan", Y.req("PUT", f"/api/scans/{sx}/job", {"text": "x" * 200})[0] in (403, 404))
    check("Y cannot upload into X's project", Y.upload(project=pX)[0], 404)
    check("malformed id: 404, not 500", Y.req("GET", "/api/scans/not-a-uuid'--")[0], 404)
    check("malformed project id: 400/404", Y.req("GET", "/api/projects/%27%20OR%201=1--/timeline")[0] in (400, 404))
    check("non-admin: admin API hidden", Y.req("GET", "/api/admin/users")[0], 404)
    check("non-admin: impersonation stop refused", Y.req("POST", "/api/admin/impersonate/stop")[0], 400)
    R = Client("runner", PROD)
    check("runner API without a token", R.raw("POST", "/runner/v1/jobs/request", {"capabilities": []})[0], 401)
    check("runner API with a forged token",
          R.raw("GET", f"/runner/v1/jobs/{uuid.uuid4()}/pdf", headers={"Authorization": "Bearer " + "A" * 43})[0], 401)
    check("runner registration with a wrong token",
          R.raw("POST", "/runner/v1/register", {"name": "evil", "registration_token": "x" * 40, "labels": {}})[0], 403)
    check("mass assignment refused (unknown JSON field)", X.req("PATCH", f"/api/projects/{pX}", {"name": "ok", "user_id": "x"})[0], 400)

    print("== A05 CSRF / headers ==")
    st, _, _ = X.raw("POST", "/api/projects", {"name": "csrf"}, {"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"})
    check("cross-site POST refused (CSRF)", st, 403)
    _, h, _ = Anon.raw("GET", "/api/me")
    check("API: CSP frame-ancestors + nosniff",
          "frame-ancestors 'none'" in (h.get("Content-Security-Policy") or "") and h.get("X-Content-Type-Options") == "nosniff")
    _, h, _ = Client("site", PROD).raw("GET", "/")
    check("site: anti-clickjacking + nosniff + HSTS",
          "frame-ancestors 'none'" in (h.get("Content-Security-Policy") or "") and h.get("X-Content-Type-Options") == "nosniff"
          and h.get("Strict-Transport-Security") is not None)
    st, _, b = Anon.raw("GET", "/api/nope")
    check("unknown API path: 404 without a stack trace", st == 404 and b"goroutine" not in b)

    print("== A03 injection / XSS / upload ==")
    st, js = X.upload(filename="<img src=x onerror=alert(1)>; DROP TABLE scans;--.pdf")
    s = X.wait(js["id"])
    check("filename sanitized (no < > \" ;)", not any(c in s["filename"] for c in '<>";'))
    slug = X.req("POST", f"/api/scans/{js['id']}/share")[1]["share_url"].rsplit("/", 1)[1]
    check("share page: no raw HTML injection", b"<img src=x" not in Anon.raw("GET", f"/r/{slug}")[2])
    check("non-PDF refused (HTML disguised)", X.upload(b"<html><script>alert(1)</script></html>")[1].get("code"), "not_a_pdf")
    st, r = X.upload(b"%PDF-1.4\n" + b"0" * (6 << 20))
    check("oversized upload refused", st == 413 or (isinstance(r, dict) and r.get("code") == "too_large"))
    check("oversized job ad refused", X.req("PUT", f"/api/scans/{sx}/job", {"text": "x" * 200000})[0] in (400, 403, 413))
    check("oversized project name refused", X.req("POST", "/api/projects", {"name": "x" * 5000})[0], 400)
    check("huge JSON body refused", X.raw("POST", "/api/projects", b"{" * 200000, ctype="application/json")[0] in (400, 413))
    check("stats: injection-like parameters handled",
          X.req("GET", "/api/stats?source=cv&family=%27%3BSELECT%201--&kind=x&limit=999999")[0] in (200, 400))

    print("== worker: hostile PDF through the whole pipeline ==")
    hostile = dict(mkpdf.files())["hugetext"]
    st, r = X.upload(hostile, "hugetext.pdf")
    t0 = time.time()
    s = X.wait(r["id"], timeout=150)
    check(f"31 KB hostile PDF ends with a report, no retry loop ({s['status']} in {time.time() - t0:.0f} s)",
          s["status"], "done")
finally:
    print("== cleanup ==")
    X.req("DELETE", "/api/me", {"confirm": ex})
    Y.req("DELETE", "/api/me", {"confirm": ey})
finish()
