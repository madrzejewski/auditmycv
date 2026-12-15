"""AuditMyCV analyzer: the program that runs inside the sandbox, once per PDF.

It reuses atscheck (analyzer/atscheck, from the latex-cv-examples repository:
three text extractors and the checks), and adds what a public service needs:

- hard caps: file size, page count (checked before any extraction), text size;
- page-limited extractors (pdftotext -l, pdfminer maxpages, pypdf pages[:n]);
- resource limits on itself (address space, CPU time, file size), on top of
  the sandbox's own;
- a stable JSON output (one object on stdout), with a finding id per check and
  a 0-100 score; never a traceback, never the input echoed on error.

Input: the PDF on stdin (sandbox drivers) or as the first argument (local
testing). Limits from ATSCAN_MAX_PAGES / ATSCAN_MAX_CHARS / ATSCAN_MAX_BYTES.
"""

import json
import os
import re
import resource
import subprocess
import sys
import time
import tempfile
from collections import Counter
from dataclasses import asdict

import advice
import atsregex
from atscheck import checks, extract
from codes import code_of

MAX_BYTES = int(os.environ.get("ATSCAN_MAX_BYTES", 5 * 1024 * 1024))
MAX_PAGES = int(os.environ.get("ATSCAN_MAX_PAGES", 10))
MAX_CHARS = int(os.environ.get("ATSCAN_MAX_CHARS", 60_000))
TIKA_JAR = os.environ.get("ATSCAN_TIKA_JAR", "/opt/tika/tika-app.jar")
# A small, bounded JVM: it must fit in the sandbox (and under RLIMIT_AS).
JAVA_OPTS = ["-Xmx256m", "-Xss512k", "-XX:+UseSerialGC", "-XX:-UsePerfData", "-XX:TieredStopAtLevel=1",
             "-XX:CompressedClassSpaceSize=64m", "-XX:ReservedCodeCacheSize=32m", "-XX:MaxMetaspaceSize=128m",
             "-Djava.awt.headless=true"]


def limit_self() -> None:
    """Defense in depth: the sandbox already caps memory and time."""
    gib = 1024 ** 3
    resource.setrlimit(resource.RLIMIT_AS, (int(1.5 * gib), int(1.5 * gib)))
    resource.setrlimit(resource.RLIMIT_CPU, (50, 55))
    resource.setrlimit(resource.RLIMIT_FSIZE, (64 * 1024 * 1024, 64 * 1024 * 1024))
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))


def fail(code: str) -> dict:
    return {"version": 2, "ok": False, "error_code": code, "pages": 0, "chars": 0, "truncated": False,
            "verdict": "fail", "score": 0, "counts": {}, "findings": [], "properties": {}, "fonts": [],
            "extractors": [], "text": "", "texts": {}, "keywords": [], "contact": {"email": False, "phone": False},
            "profile": None, "openresume": None, "ats": None, "engine": engine()}


CHILD_CODE = """
import json, sys
kind, path, pages, cap = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
sys.path.insert(0, sys.argv[5])
if kind == "profile":
    from cvprofile import parse_profile
    text = json.dumps(parse_profile(path, pages), ensure_ascii=False)
elif kind == "pdfminer":
    from pdfminer.high_level import extract_text
    text = extract_text(path, maxpages=pages)
else:
    from pypdf import PdfReader
    text = "\\n".join(page.extract_text() or "" for page in PdfReader(path).pages[:pages])
sys.stdout.write(text[:cap])
"""
CHILD_MEMORY = 384 * 1024 * 1024  # bytes of address space
CHILD_CPU = 15  # seconds of CPU
CHILD_WALL = 20  # seconds
# Overall deadline, under the sandbox's own (60 s by default): each external
# tool only gets the time that is left, so a slow PDF ends with a partial
# report rather than a killed sandbox.
DEADLINE_SECONDS = float(os.environ.get("ATSCAN_DEADLINE", 40))
_started = time.monotonic()


def remaining(limit: float) -> float:
    left = DEADLINE_SECONDS - (time.monotonic() - _started)
    if left < 2:
        raise ExtractorLimit("too_complex: no time left")
    return min(limit, left)


class ExtractorLimit(Exception):
    """An extractor went past its memory or time budget (hostile or very complex PDF)."""


def _child_limits() -> None:
    resource.setrlimit(resource.RLIMIT_AS, (CHILD_MEMORY, CHILD_MEMORY))
    resource.setrlimit(resource.RLIMIT_CPU, (CHILD_CPU, CHILD_CPU + 1))


def isolated(kind: str, path: str, max_pages: int) -> str:
    try:
        out = subprocess.run([sys.executable, "-B", "-c", CHILD_CODE, kind, path, str(max_pages), str(MAX_CHARS * 2),
                              os.path.dirname(os.path.abspath(__file__))],
                             capture_output=True, timeout=remaining(CHILD_WALL), preexec_fn=_child_limits)
    except subprocess.TimeoutExpired as error:
        raise ExtractorLimit("too_complex: time limit") from error
    if out.returncode != 0:
        # Killed by RLIMIT_CPU (SIGXCPU) or out of memory (MemoryError): the
        # traceback stays here, only its last line is kept.
        last = (out.stderr.decode("utf-8", "replace").strip().splitlines() or ["killed"])[-1]
        raise ExtractorLimit("too_complex: " + last[:120])
    return out.stdout.decode("utf-8", "replace")


def page_limited_extractors(max_pages: int) -> None:
    """Patch atscheck's extractors so that none reads past max_pages."""

    def pdftotext(path: str, layout: bool = False) -> str:
        return extract._run("pdftotext", "-enc", "UTF-8", "-l", str(max_pages),
                            *(["-layout"] if layout else []), path, "-")

    # The pure-Python extractors run in a child process with their own
    # memory, CPU and time limits: a small hostile PDF (thousands of text
    # objects) can make pdfminer's layout analysis run for minutes and eat
    # gigabytes. When a child is killed, that extractor reports an error and
    # the analysis goes on with the others, instead of the whole sandbox dying.
    def pdfminer_text(path: str) -> str:
        return isolated("pdfminer", path, max_pages)

    def pypdf_text(path: str) -> str:
        return isolated("pypdf", path, max_pages)

    original_run = extract._run

    def run(*args: str) -> str:
        if args and args[0] == "pdffonts":
            args = ("pdffonts", "-l", str(max_pages), *args[1:])
        return original_run(*args)

    extract.pdftotext, extract.pdfminer_text, extract.pypdf_text = pdftotext, pdfminer_text, pypdf_text
    extract._run = run


def tika_text(path: str) -> str:
    """Apache Tika (PDFBox underneath): the text extraction of many Java
    recruitment and search stacks. Plain text, UTF-8."""
    out = subprocess.run(["java", *JAVA_OPTS, "-Djava.io.tmpdir=" + os.path.dirname(path), "-jar", TIKA_JAR, "--text", "--encoding=UTF-8", path],
                         capture_output=True, timeout=remaining(30), check=True)
    return out.stdout.decode("utf-8", "replace")


def engine() -> dict:
    """The engine manifest written at build time (version + tool versions)."""
    try:
        with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "engine.json"), encoding="utf-8") as f:
            return json.load(f)
    except OSError:
        return {"version": "dev", "tools": {}}


OPENRESUME = os.environ.get("ATSCAN_OPENRESUME", "/opt/openresume/openresume-parser.mjs")


def _cap(value, n=160) -> str:
    return " ".join(str(value or "").split())[:n]


def openresume_profile(path: str) -> dict | None:
    """OpenResume's parser (AGPL-3.0, a separate program, unmodified): a
    simple, English-oriented ATS parser. Its view next to ours shows how much
    the result depends on the parser."""
    out = subprocess.run(["node", "--no-deprecation", "--max-old-space-size=192", OPENRESUME, path],
                         capture_output=True, timeout=remaining(25), check=True)
    r = json.loads(out.stdout.decode("utf-8", "replace") or "{}")
    p = r.get("profile") or {}
    work = [{"title": _cap(w.get("jobTitle")), "organization": _cap(w.get("company")), "dates": _cap(w.get("date"), 40)}
            for w in r.get("workExperiences") or [] if any(w.get(k) for k in ("jobTitle", "company", "date"))]
    edu = [{"title": _cap(e.get("degree")), "organization": _cap(e.get("school")), "dates": _cap(e.get("date"), 40)}
           for e in r.get("educations") or [] if any(e.get(k) for k in ("degree", "school", "date"))]
    skills = [_cap(s, 120) for s in (r.get("skills") or {}).get("descriptions") or [] if s]
    return {
        "fields": {"name": _cap(p.get("name")), "email": _cap(p.get("email")), "phone": _cap(p.get("phone")),
                   "location": _cap(p.get("location")), "url": _cap(p.get("url")), "summary": _cap(p.get("summary"), 400)},
        "experience": work[:20], "education": edu[:10], "skills": skills[:20],
    }


def profile_findings(p: dict) -> list[tuple[str, checks.Finding]]:
    """What the candidate form would miss, as findings."""
    fields = p["fields"]
    labels = {"name": "name", "email": "email", "phone": "phone", "location": "location"}
    missing = [label for key, label in labels.items() if not fields.get(key)]
    if not p["experience"]:
        missing.append("work experience (no job found next to a date)")
    if not p["education"]:
        missing.append("education (no degree found next to a date)")
    if not p["skills"]:
        missing.append("skills (no skills section found)")
    undated = [e for e in p["experience"] if not e["dates"]]
    level = "ok" if p["completeness"] >= 85 else "warn"  # detached dates have their own finding
    detail = ("The form an ATS fills in from your CV: name, contact details, jobs with their dates, schools, skills. "
              "What it cannot place is not lost, but it is not in the fields recruiters filter on.")
    if not fields.get("name"):
        detail += " Put your name alone on the first line, in plain text."
    if not p["experience"]:
        detail += " Write each position with its dates on the same line or the line next to it (\"2020 – 2024\")."
    findings = []
    if undated:
        findings.append(("profile_dates", checks.Finding(
            "warn", f"{len(undated)} position(s) found without their dates",
            "The parser finds the jobs, but not the dates next to them: they are read elsewhere in the text, "
            "usually because they sit in a separate column. An ATS then cannot compute your experience or sort "
            "your career. Put the dates on the line of the job title or the company.",
            [f"position: {e['title']}" for e in undated[:4]] + [f"date read apart: {d}" for d in p.get("detached_dates", [])[:4]])))
    return findings + [("profile", checks.Finding(level, f"Candidate form: {p['completeness']}% of the usual fields filled",
                                       detail if level != "ok" else "", [f"missing: {m}" for m in missing]))]


def precheck(path: str) -> tuple[str | None, dict]:
    """pdfinfo before anything else: refuse encrypted files and too many pages."""
    try:
        out = subprocess.run(["pdfinfo", "-enc", "UTF-8", path], capture_output=True, text=True,
                             timeout=15, check=True).stdout
    except (subprocess.SubprocessError, OSError):
        return "not_a_pdf", {}
    info = {}
    for line in out.splitlines():
        key, _, value = line.partition(":")
        info[key.strip()] = value.strip()
    if info.get("Encrypted", "no").startswith("yes"):
        return "encrypted", info
    try:
        pages = int(info.get("Pages", "0"))
    except ValueError:
        return "not_a_pdf", info
    if pages < 1:
        return "not_a_pdf", info
    if pages > MAX_PAGES:
        return "too_many_pages", info
    return None, info


TECH = re.compile(r"[A-Za-zÀ-ÿ][A-Za-zÀ-ÿ0-9+#./-]*[A-Za-z0-9+#]")


def local_keywords(text: str, limit: int = 60) -> list[str]:
    """Frequent technical-looking terms (capitals, digits, + or #), no AI."""
    words = [w for w in TECH.findall(text)
             if re.search(r"[A-Z0-9+#]", w) and w.casefold() not in checks.STOPWORDS and 1 < len(w) <= 40
             and not checks.EMAIL.fullmatch(w)]
    seen, out = set(), []
    for word, _ in Counter(words).most_common():
        key = word.casefold()
        if key not in seen:
            seen.add(key)
            out.append(word)
        if len(out) == limit:
            break
    return out


def run_checks(facts: extract.PdfFacts, filename: str) -> list[tuple[str, checks.Finding]]:
    """atscheck.run_checks, with a stable id per check."""
    tagged: list[tuple[str, checks.Finding]] = [("text_layer", checks.check_text_layer(facts))]
    if tagged[0][1].level == "fail":
        return tagged + [("fonts", checks.check_fonts(facts)), ("metadata", checks.check_metadata(facts))]
    tagged += [("extractors", checks.check_extractors(facts)), ("pages", checks.check_pages(facts)),
               ("fonts", checks.check_fonts(facts))]
    tagged += [("characters", f) for f in checks.check_strange_characters(facts)]
    tagged += [("ligatures", checks.check_ligatures(facts)), ("bullets", checks.check_bullets(facts))]
    tagged += [("contact", f) for f in checks.check_contact(facts)]
    tagged += [("sections", f) for f in checks.check_sections(facts)]
    tagged += [("label_columns", checks.check_label_columns(facts)), ("dates", checks.check_dates(facts)),
               ("metadata", checks.check_metadata(facts))]
    return tagged


# Per-extractor texts shown side by side on the report: each one capped.
TEXT_CAP = int(os.environ.get("ATSCAN_TEXT_CAP", 30_000))


def score(findings: list[checks.Finding]) -> int:
    fails = sum(1 for f in findings if f.level == "fail")
    warns = sum(1 for f in findings if f.level == "warn")
    value = 100 - 22 * fails - 7 * warns
    if findings and findings[0].level == "fail":  # no text layer: unreadable
        value = min(value, 10)
    return max(0, min(100, value))


def analyze(path: str) -> dict:
    code, info = precheck(path)
    if code:
        return fail(code)
    page_limited_extractors(MAX_PAGES)
    facts = extract.read_pdf(path)
    try:
        facts.extractions.append(extract.Extraction("tika", tika_text(path)))
    except Exception as error:  # noqa: BLE001 - a failing extractor is a finding
        facts.extractions.append(extract.Extraction("tika", error=type(error).__name__))

    truncated = False
    for extraction in facts.extractions:
        if len(extraction.text) > MAX_CHARS:
            extraction.text, truncated = extraction.text[:MAX_CHARS], True
    facts.layout_text = facts.layout_text[:MAX_CHARS]

    tagged = run_checks(facts, "cv.pdf")
    for fid, f in tagged:
        if fid == "extractors" and f.level == "ok":  # atscheck says "Three"
            f.title = f"{len(facts.extractions)} extractors read the file"
    try:
        # pdfminer's layout analysis again: in a limited child process too.
        profile = json.loads(isolated("profile", path, MAX_PAGES) or "null")
        if profile is not None:
            tagged += profile_findings(profile)
    except Exception:  # noqa: BLE001
        profile = None
    try:
        openresume = openresume_profile(path)
    except Exception:  # noqa: BLE001
        openresume = None
    readability = [f for _, f in tagged]
    counts = {level: sum(1 for f in readability if f.level == level) for level in ("ok", "warn", "fail")}
    verdict = "fail" if counts["fail"] else ("warn" if counts["warn"] else "ok")
    text = facts.main_text
    ats = atsregex.extract(text)
    pages = int(info.get("Pages", "0"))
    tips = advice.check(text, pages, ats, profile, advice.image_count(path))
    if profile and any(s.get("role") == "summary" for s in profile.get("sections") or []):
        tips = [a for a in tips if a.code != "summary.missing"]

    out_findings = []
    for fid, f in tagged:
        code, params = code_of(fid, f)
        out_findings.append({"id": fid, **asdict(f), "code": code, "params": {k: str(v) for k, v in params.items()}})
    for a in tips:
        out_findings.append({"id": a.id, "level": a.level, "title": a.title, "detail": a.detail, "samples": a.samples,
                             "code": a.code, "params": {k: str(v) for k, v in a.params.items()}, "kind": "advice"})
    counts["info"] = sum(1 for a in tips if a.level == "info")
    texts = {e.name: e.text[:TEXT_CAP] for e in facts.extractions if e.text}
    if facts.layout_text:
        texts["pdftotext-layout"] = facts.layout_text[:TEXT_CAP]
    return {
        "version": 2,
        "ok": True,
        "pages": pages,
        "chars": len(text),
        "truncated": truncated,
        "verdict": verdict,
        "score": score(readability),
        "counts": counts,
        "findings": out_findings,
        "properties": {k: v for k, v in facts.info.items() if k != "error"},
        "fonts": [asdict(f) for f in facts.fonts],
        "extractors": [{"name": e.name, "chars": len(e.text), **({"error": e.error[:300]} if e.error else {})}
                       for e in facts.extractions],
        "text": text,
        "texts": texts,
        "keywords": local_keywords(text),
        "contact": {"email": bool(checks.EMAIL.search(text)), "phone": bool(checks.PHONE.search(text))},
        "profile": profile,
        "openresume": openresume,
        "ats": ats,
        "engine": engine(),
    }


def main() -> int:
    limit_self()
    try:
        if len(sys.argv) > 1:
            with open(sys.argv[1], "rb") as source:
                data = source.read(MAX_BYTES + 1)
        else:
            data = sys.stdin.buffer.read(MAX_BYTES + 1)
        if len(data) > MAX_BYTES:
            result = fail("too_large")
        elif b"%PDF-" not in data[:1024]:
            result = fail("not_a_pdf")
        else:
            with tempfile.TemporaryDirectory(prefix="atscan-") as work:
                path = os.path.join(work, "cv.pdf")
                with open(path, "xb") as target:
                    target.write(data)
                del data
                result = analyze(path)
    except MemoryError:
        result = fail("too_complex")
    except Exception:  # noqa: BLE001 - the error type is not for the client
        result = fail("internal")
    sys.stdout.write(json.dumps(result, ensure_ascii=False))
    sys.stdout.flush()
    return 0


if __name__ == "__main__":
    sys.exit(main())
