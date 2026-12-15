"""Stable codes and parameters for atscheck's findings.

atscheck (the checks of the latex-cv-examples repository, copied in
analyzer/atscheck) writes its findings in English. The website translates them: it needs a code per
variant of each check, and the values that go into the sentence. atscheck
is left untouched; this module recognises each variant from its title.
"""

import re

from atscheck import checks

# (finding id, title pattern, code, function returning the parameters)
RULES = [
    ("text_layer", r"^Almost no text", "text_layer.missing", None),
    ("text_layer", r"^The PDF has a text layer", "text_layer.ok", lambda f: {"chars": _num(f.detail)}),
    ("extractors", r"^An extractor failed", "extractors.failed", None),
    ("extractors", r"extractors read the file$", "extractors.ok", lambda f: {"count": _num(f.title)}),
    ("pages", r"^\d+ pages$", "pages.many", lambda f: {"pages": _num(f.title)}),
    ("pages", r"^\d+ pages?$", "pages.ok", lambda f: {"pages": _num(f.title)}),
    ("fonts", r"^Font problems", "fonts.problem", None),
    ("fonts", r"^Fonts embedded", "fonts.ok", lambda f: {"count": _num(f.detail)}),
    ("characters", r"^Unreadable characters", "characters.unreadable", None),
    ("characters", r"^Icons extracted", "characters.icons", None),
    ("characters", r"^No icon", "characters.ok", None),
    ("ligatures", r"^Ligatures extracted", "ligatures.found", None),
    ("ligatures", r"^No ligature", "ligatures.ok", None),
    ("bullets", r"^Bullets detached", "bullets.detached", None),
    ("bullets", r"^Bullets stay", "bullets.ok", None),
    ("contact", r"^No email address found", "contact.email_missing", None),
    ("contact", r"^No phone number found", "contact.phone_missing", None),
    ("contact", r"^The email address is only found", "contact.email_partial", lambda f: {"extractors": f.detail.removeprefix("Found by ")}),
    ("contact", r"^The phone number is only found", "contact.phone_partial", lambda f: {"extractors": f.detail.removeprefix("Found by ")}),
    ("contact", r"^The email address is found", "contact.email_ok", None),
    ("contact", r"^The phone number is found", "contact.phone_ok", None),
    ("sections", r"^Usual section titles not found", "sections.missing", lambda f: {"sections": f.title.split(": ", 1)[-1]}),
    ("sections", r"^Usual section titles found", "sections.ok", None),
    ("sections", r"^The extractors read the sections in different orders", "sections.order", None),
    ("label_columns", r"^Labels read apart", "label_columns.apart", None),
    ("label_columns", r"^Labels stay", "label_columns.ok", None),
    ("dates", r"^No dates found", "dates.none", None),
    ("dates", r"^Several date formats", "dates.mixed", None),
    ("dates", r"^One date format", "dates.ok", lambda f: {"count": _after(f.detail, r":\s*(\d+) dates")}),
    ("metadata", r"^The PDF has no title", "metadata.no_title", None),
    ("metadata", r"^PDF properties", "metadata.ok", None),
    ("profile_dates", r"position\(s\) found without their dates", "profile.undated", lambda f: {"count": _num(f.title)}),
    ("profile", r"^Candidate form", "profile.completeness", lambda f: {"percent": _num(f.title)}),
]


def _after(text: str, pattern: str) -> str:
    m = re.search(pattern, text or "")
    return m.group(1) if m else ""


def _num(text: str) -> str:
    m = re.search(r"\d+", text or "")
    return m.group(0) if m else ""


def code_of(fid: str, finding: checks.Finding) -> tuple[str, dict]:
    for rule_id, pattern, code, params in RULES:
        if code == "pages.many" and finding.level == "ok":
            continue
        if rule_id == fid and re.search(pattern, finding.title):
            return code, (params(finding) if params else {})
    return "", {}
