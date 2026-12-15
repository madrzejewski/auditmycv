"""Writes engine.json at image build time: the engine version and the exact
version of every tool inside the image. Reports carry it, so a result can
always be traced to what produced it."""
import hashlib
import json
import pathlib
import re
import subprocess
import sys

import pdfminer
import pypdf

root = pathlib.Path(sys.argv[1])


def tree_hash(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    for f in sorted(path.rglob("*.py")):
        h.update(f.relative_to(path).as_posix().encode())
        h.update(f.read_bytes())
    return h.hexdigest()[:12]


def cmd_version(args, pattern):
    out = subprocess.run(args, capture_output=True, text=True)
    m = re.search(pattern, out.stdout + out.stderr)
    return m.group(1) if m else "unknown"


manifest = {
    "version": (root / "VERSION").read_text().strip(),
    "tools": {
        "atscheck": tree_hash(root / "atscheck"),
        "analyzer": hashlib.sha256(b"".join((root / f).read_bytes() for f in
                                            ("atscan_analyzer.py", "cvprofile.py", "advice.py", "atsregex.py", "codes.py"))).hexdigest()[:12],
        "pdftotext": cmd_version(["pdftotext", "-v"], r"pdftotext version (\S+)"),
        "pdfminer.six": pdfminer.__version__,
        "pypdf": pypdf.__version__,
        "tika": cmd_version(["java", "-jar", "/opt/tika/tika-app.jar", "--version"], r"Apache Tika (\S+)"),
        "java": cmd_version(["java", "-version"], r'version "([^"]+)"'),
        "pdfjs-dist": pathlib.Path("/opt/openresume/source/PDFJS_VERSION").read_text().strip(),
        "openresume": (pathlib.Path("/opt/openresume/source/OPENRESUME_COMMIT").read_text().strip()[:12]),
        "node": cmd_version(["node", "--version"], r"v(\S+)"),
        "python": sys.version.split()[0],
    },
}
(root / "engine.json").write_text(json.dumps(manifest, indent=2))
print(json.dumps(manifest))
