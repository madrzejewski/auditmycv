"""Access control (OWASP A01): anonymous capability links, explicit account import,
private reports, sharing, projects. Accounts are created and deleted here."""
import secrets

from lib import Client, check, finish

A, B, X, Y = Client("A"), Client("B"), Client("X"), Client("Y")
tag = secrets.token_hex(4)
mail = {k: f"sec-access-{k}-{tag}@atscan.local" for k in "axy"}
pw = {k: secrets.token_urlsafe(16) for k in "axy"}

print("== anonymous upload ==")
st, r = A.upload(terms=False)
check("upload without terms refused", r.get("code") if isinstance(r, dict) else st, "terms_required")
st, r = A.upload()
check("anonymous upload accepted", st in (201, 202))
sa = r["id"]
check("A owns its anonymous scan", A.wait(sa).get("owner"), True)
st, s = B.req("GET", f"/api/scans/{sa}")
check("B reads the anonymous scan by its link", st, 200)
check("B is not owner", s.get("owner"), False)
check("B cannot change the family", B.req("PUT", f"/api/scans/{sa}/family", {"family": "data"})[0], 404)
check("B cannot delete", B.req("DELETE", f"/api/scans/{sa}")[0], 404)

print("== A signs in and explicitly imports the scan ==")
check("A signs in", A.verified_account(mail["a"], pw["a"])[0], 200)
check("still anonymous before import", B.req("GET", f"/api/scans/{sa}")[0], 200)
check("confirmed import", A.req("POST", "/api/me/scans/import", {"confirm_email": mail["a"]})[1]["imported"], 1)
st, s = A.req("GET", f"/api/scans/{sa}")
check("A still reads it", st, 200)
check("A still owner", s.get("owner"), True)
_, lst = A.req("GET", "/api/scans")
check("scan listed in A's account", sa in [x["id"] for x in (lst.get("scans") if isinstance(lst, dict) else lst)])
check("B lost access after the claim", B.req("GET", f"/api/scans/{sa}")[0], 404)

print("== connected users: private by default ==")
check("X signup", X.verified_account(mail["x"], pw["x"])[0], 200)
check("Y signup", Y.verified_account(mail["y"], pw["y"])[0], 200)
sx = X.upload()[1]["id"]
X.wait(sx)
check("Y cannot read X's scan", Y.req("GET", f"/api/scans/{sx}")[0], 404)
check("anonymous cannot read X's scan", B.req("GET", f"/api/scans/{sx}")[0], 404)
check("Y cannot delete X's scan", Y.req("DELETE", f"/api/scans/{sx}")[0], 404)
check("Y cannot share X's scan", Y.req("POST", f"/api/scans/{sx}/share")[0], 404)
check("Y cannot set the family", Y.req("PUT", f"/api/scans/{sx}/family", {"family": "data"})[0], 404)
check("Y cannot keep it", Y.req("PUT", f"/api/scans/{sx}/keep", {"keep": True})[0], 404)

print("== projects and sharing ==")
pid = X.req("POST", "/api/projects", {"name": f"Proj {tag}"})[1]["id"]
check("move the scan into the project", X.req("PUT", f"/api/scans/{sx}/project", {"project_id": pid})[0] in (200, 204))
sx2 = X.upload(project=pid)[1]["id"]
X.wait(sx2)
check("Y cannot read X's timeline", Y.req("GET", f"/api/projects/{pid}/timeline")[0], 404)
check("before sharing: version 1 expires", X.req("GET", f"/api/scans/{sx}")[1].get("expires_at") is not None)
st, sh = X.req("POST", f"/api/scans/{sx2}/share")
check("share", st, 201)
slug = sh["share_url"].rsplit("/", 1)[1]
s1 = X.req("GET", f"/api/scans/{sx}")[1]
check("after sharing: sibling version no longer expires", s1.get("expires_at"), None)
check("after sharing: project_shared flag on the sibling", s1.get("project_shared"), True)
check("share page public for Y", Y.req("GET", f"/r/{slug}")[0], 200)
check("share page public for anonymous", B.req("GET", f"/r/{slug}")[0], 200)
check("shared scan still private by id", Y.req("GET", f"/api/scans/{sx2}")[0], 404)
check("unshare", X.req("DELETE", f"/api/scans/{sx2}/share")[0] in (200, 204))
check("share page gone", B.req("GET", f"/r/{slug}")[0], 404)
check("after unsharing: expiry restored", X.req("GET", f"/api/scans/{sx}")[1].get("expires_at") is not None)

print("== logout, login again ==")
A.req("POST", "/api/auth/logout")
check("logged out: own account scan unreadable", A.req("GET", f"/api/scans/{sa}")[0], 404)
check("A login", A.login(mail["a"], pw["a"])[0], 200)
check("A reads it again", A.req("GET", f"/api/scans/{sa}")[0], 200)

print("== cleanup ==")
for c, k in ((A, "a"), (X, "x"), (Y, "y")):
    check(f"{c.name} deletes its account", c.req("DELETE", "/api/me", {"confirm": mail[k]})[0] in (200, 204))
finish()
