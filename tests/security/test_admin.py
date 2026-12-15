"""Admin area: closed to others (404), impersonation, account operations,
audit log. Creates a throwaway admin with the CLI and deletes it at the end
(needs docker compose and the api container)."""
import json
import secrets

from lib import Client, check, cli, finish

tag = secrets.token_hex(4)
admin_email, admin_pw = f"sec-admin-{tag}@atscan.local", secrets.token_urlsafe(18)
u_email, u_pw = f"sec-user-{tag}@atscan.local", secrets.token_urlsafe(16)
cli("create-admin", admin_email, admin_pw)
A, U = Client("admin"), Client("user")
try:
    check("admin login", A.login(admin_email, admin_pw)[0], 200)
    check("overview", A.req("GET", "/api/admin/overview")[0], 200)
    check("runners", A.req("GET", "/api/admin/runners")[0], 200)
    check("stuck runs", A.req("GET", "/api/admin/runs?state=stuck")[0], 200)
    check("failed jobs", A.req("GET", "/api/admin/jobs?state=failed")[0], 200)

    check("user signup", U.verified_account(u_email, u_pw)[0], 200)
    sid = U.upload()[1]["id"]
    U.wait(sid)
    check("non-admin gets 404 on the admin API", U.req("GET", "/api/admin/overview")[0], 404)
    check("anonymous gets 404 on the admin API", Client("anon").req("GET", "/api/admin/users")[0], 404)

    l = A.req("GET", f"/api/admin/users?q=sec-user-{tag}")[1]
    uid = l["users"][0]["id"]
    check("user search", l["users"][0]["email"], u_email)
    st, d = A.req("GET", f"/api/admin/users/{uid}")
    check("user detail", st, 200)
    check("detail lists the scan", any(s["id"] == sid for s in d["scans"]))
    acts = {e["action"] for e in d["audit"]}
    check("signup and upload audited", {"signup", "upload"} <= acts)
    check("audit entries carry the IP", all(e["ip"] for e in d["audit"] if e["action"] in ("signup", "upload")))
    check("upload records the terms", next(e for e in d["audit"] if e["action"] == "upload")["details"].get("terms_accepted"), True)

    runs = A.req("GET", f"/api/admin/runs?scan={sid}")[1]["runs"]
    check("runs by scan", len(runs) >= 1)
    st, rd = A.req("GET", f"/api/admin/runs/{runs[0]['id']}")
    check("run detail with report", st == 200 and rd["report"] is not None)
    check("a done run cannot be requeued", A.req("POST", f"/api/admin/runs/{runs[0]['id']}/requeue")[0], 409)

    print("== impersonation ==")
    me_id = A.req("GET", "/api/me")[1]["user"]["id"]
    check("impersonating oneself refused", A.req("POST", f"/api/admin/users/{me_id}/impersonate")[0], 403)
    check("impersonate", A.req("POST", f"/api/admin/users/{uid}/impersonate")[0], 200)
    me = A.req("GET", "/api/me")[1]
    check("me is the user", me["user"]["email"], u_email)
    check("impersonator shown", me.get("impersonator"), admin_email)
    check("reads the user's private report", A.req("GET", f"/api/scans/{sid}")[0], 200)
    check("admin API closed while impersonating", A.req("GET", "/api/admin/overview")[0], 404)
    check("stop", A.req("POST", "/api/admin/impersonate/stop")[0], 204)
    check("back to the admin", A.req("GET", "/api/me")[1]["user"]["email"], admin_email)
    au = A.req("GET", f"/api/admin/audit?user={uid}&action=admin_impersonate")[1]
    check("impersonation audited (start and stop)", sorted(e["action"] for e in au["entries"]),
          ["admin_impersonate", "admin_impersonate_stop"])

    print("== account operations ==")
    check("weak password refused", A.req("POST", f"/api/admin/users/{uid}/password", {"password": "short"})[0], 400)
    check("set password", A.req("POST", f"/api/admin/users/{uid}/password", {"password": secrets.token_urlsafe(14)})[0], 204)
    check("the user's session is revoked", U.req("GET", "/api/me")[1]["user"], None)
    check("email already taken", A.req("PATCH", f"/api/admin/users/{uid}", {"email": admin_email})[0], 409)
    new_email = f"sec-user2-{tag}@atscan.local"
    check("edit email", A.req("PATCH", f"/api/admin/users/{uid}", {"email": new_email})[0], 204)
    check("send a reset link", A.req("POST", f"/api/admin/users/{uid}/reset")[0], 204)
    st, ex = A.req("GET", f"/api/admin/users/{uid}/export")
    ex = json.loads(ex) if isinstance(ex, bytes) else ex
    check("export", st, 200)
    check("export content", ex["user"]["email"], new_email)
    check("export has no password hash", "password_hash" not in json.dumps(ex))
    check("delete with wrong confirmation", A.req("DELETE", f"/api/admin/users/{uid}", {"confirm": "nope"})[0], 400)
    check("delete", A.req("DELETE", f"/api/admin/users/{uid}", {"confirm": new_email})[0], 204)
    check("user gone", A.req("GET", f"/api/admin/users/{uid}")[0], 404)
    au = A.req("GET", f"/api/admin/audit?user={uid}&action=admin_")[1]
    check("audit survives the deletion", "admin_user_delete" in [e["action"] for e in au["entries"]])
    check("purge", A.req("POST", "/api/admin/purge")[0], 200)
    check("bad IP filter refused", A.req("GET", "/api/admin/audit?ip=not-an-ip")[0], 400)
finally:
    cli("users", "delete", admin_email, "--confirm", admin_email)
    try:
        cli("users", "delete", u_email, "--confirm", u_email)
    except Exception:
        pass  # already deleted by the test
finish()
