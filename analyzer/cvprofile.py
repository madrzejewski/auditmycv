"""The candidate profile an ATS would fill in from a CV: a rule-based parser.

ATS parsers do not "understand" a CV: they read lines of text with their
position and font, find section titles, then apply rules to fill fields
(name, contact, jobs, schools, skills). This module does the same, so the
report can show "here is the candidate form an ATS would create from your
file", and what it misses.

Written for ATScan, in the spirit of rule-based parsers such as OpenResume's
(no code taken from it). Input: the PDF path. It only uses pdfminer.six,
already one of the three extractors.

How it reads:
1. lines, in pdfminer's reading order, with font size and boldness;
2. section titles: short lines, upper case or bold or larger, matching a
   known title (French and English), or at least looking like a title;
3. the lines before the first section are the header: name (scored: words
   only, capitalised, large, bold, early), headline, contact details;
4. experience and education: an entry starts at each date range; the title
   and the organisation are the text around it (job-title words decide which
   is which);
5. skills and languages: split on separators, "Label: a, b" understood.
"""

import re
import statistics
from dataclasses import dataclass

from pdfminer.high_level import extract_pages
from pdfminer.layout import LAParams, LTChar, LTTextContainer, LTTextLine


@dataclass
class Line:
    text: str
    page: int
    x: float
    top: float
    size: float
    bold: bool


SECTIONS = {
    "summary": r"(professional )?summary|profile|profil|about( me)?|[àa] propos|objective|objectif|r[ée]sum[ée]|pr[ée]sentation",
    "experience": r"(professional |work )?experiences?|employment( history)?|work history|career|exp[ée]riences?( professionnelles?)?|parcours( professionnel)?",
    "education": r"education|academic( background)?|formations?|dipl[ôo]mes?|[ée]tudes|cursus",
    "skills": r"(technical |key |core )?skills|competenc(ies|es)|comp[ée]tences( techniques| cl[ée]s)?|savoir-faire|technologies|outils|tools|expertise",
    "languages": r"languages?|langues?",
    "projects": r"projects?|projets?|r[ée]alisations?",
    "certifications": r"certifications?|certificates?|licen[cs]es",
    "interests": r"interests|hobbies|loisirs|centres d'int[ée]r[êe]t|activit[ée]s",
    "contact": r"contact|coordonn[ée]es|informations personnelles|personal (details|information)",
    "publications": r"publications?|talks|conf[ée]rences",
    "volunteering": r"volunteer(ing)?|b[ée]n[ée]volat|engagements?",
}

EMAIL = re.compile(r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+")
PHONE = re.compile(r"(?<![\w])(\+?\d[\d .()/-]{7,}\d)(?![\w])")
URL = re.compile(r"(?i)\b(?:https?://)?(?:www\.)?(?:linkedin\.com/[\w/-]+|github\.com/[\w/-]+|gitlab\.com/[\w/-]+|[\w-]+\.(?:dev|io|me|fr|com|net|org)(?:/[\w/-]*)?)")
POSTCODE_CITY = re.compile(r"\b\d{5}\s+[A-ZÀ-Ý][\wÀ-ÿ'-]+(?:[ -][A-ZÀ-Ý][\wÀ-ÿ'-]+)*")
CITY_COUNTRY = re.compile(r"\b[A-ZÀ-Ý][\wÀ-ÿ'-]+(?:[ -][A-ZÀ-Ý][\wÀ-ÿ'-]+)*,\s*[A-ZÀ-Ý][\wÀ-ÿ'-]+(?: [A-ZÀ-Ý][\wÀ-ÿ'-]+)?\b")

MONTH = (r"(?:jan|feb|f[ée]v|mar|apr|avr|may|mai|jun|juin|jul|juil|aug|ao[ûu]t|sep|sept|oct|nov|dec|d[ée]c)"
         r"[a-zéû]*\.?")
DATE = rf"(?:{MONTH}\s+)?(?:(?:0?[1-9]|1[0-2])[/.-])?(?:19|20)\d{{2}}"
PRESENT = r"(?:present|now|current|today|aujourd'hui|actuel(?:lement)?|en cours|ce jour|maintenant)"
DATE_RANGE = re.compile(rf"(?i)({DATE})\s*(?:[-–—]|to|à|au|jusqu'à)\s*({DATE}|{PRESENT})|(?:since|depuis)\s+({DATE})|\b({DATE})\b")

TITLE_WORDS = re.compile(
    r"(?i)\b(ing[ée]nieur[e]?|engineer|d[ée]veloppeu(?:r|se)|developer|manager|consultant[e]?|technicien(?:ne)?|"
    r"technician|chef|head|responsable|administrat(?:eur|rice)|administrator|analyst[e]?|stagiaire|intern|lead|"
    r"architect[e]?|directeur|directrice|director|designer|assistant[e]?|officer|sp[ée]cialiste|specialist|"
    r"charg[ée]e?|product owner|scrum master|devops|sre|cto|ceo|data scientist|alternant[e]?|apprenti[e]?)\b")
DEGREE_WORDS = re.compile(
    r"(?i)\b(master|mast[èe]re|licence|bachelor|bts|dut|but|dipl[ôo]me|degree|doctorat|phd|ph\.d|mba|bac(?:calaur[ée]at)?|"
    r"msc|bsc|m\.sc|b\.sc|ing[ée]nieur|engineering degree|cap|certificat)\b")
SCHOOL_WORDS = re.compile(r"(?i)\b(universit[ée]|university|[ée]cole|school|institut[e]?|iut|lyc[ée]e|college|coll[èe]ge|insa|polytech|business school|academy|acad[ée]mie)\b")
NOT_A_NAME = re.compile(r"(?i)\b(cv|curriculum|vitae|resume|résumé|page|contact)\b")
BULLET_START = ("•", "-", "–", "◦", "▪", "○", "◯", "●", "*", "·", "▸", "►", "‣")
SEPARATORS = re.compile(r"\s*(?:[,;|•·▪◦●]|\s-\s|\s–\s)\s*")


def _lines(path: str, max_pages: int) -> list[Line]:
    out: list[Line] = []
    params = LAParams()
    for page_no, page in enumerate(extract_pages(path, maxpages=max_pages, laparams=params), start=1):
        for box in page:
            if not isinstance(box, LTTextContainer):
                continue
            for item in box:
                if not isinstance(item, LTTextLine):
                    continue
                text = " ".join(item.get_text().split())
                if not text:
                    continue
                chars = [c for c in item if isinstance(c, LTChar)]
                sizes = [c.size for c in chars] or [0.0]
                bold = sum(1 for c in chars if re.search(r"(?i)bold|black|heavy|semibold|demi", c.fontname)) > len(chars) / 2
                out.append(Line(text, page_no, item.x0, page.height - item.y1 + (page_no - 1) * 10_000,
                                statistics.median(sizes), bold))
    return out


def _section_role(text: str) -> str | None:
    cleaned = re.sub(r"[^\w\s'&/-]", "", text).strip().lower()
    for role, pattern in SECTIONS.items():
        if re.fullmatch(pattern, cleaned):
            return role
    return None


def _is_heading(line: Line, body_size: float) -> str | None:
    words = line.text.split()
    if not words or len(words) > 5 or len(line.text) > 45 or any(ch.isdigit() for ch in line.text) or "@" in line.text:
        return None
    role = _section_role(line.text)
    letters = [c for c in line.text if c.isalpha()]
    looks = (letters and all(c.isupper() for c in letters)) or line.bold or line.size > body_size * 1.15
    if role and (looks or len(words) <= 3):
        return role
    return None


def _split_items(lines: list[str]) -> list[str]:
    items = []
    for text in lines:
        if ":" in text:
            text = text.split(":", 1)[1]
        # Keep "Linux (Debian, RHEL)" whole: protect separators inside brackets.
        text = re.sub(r"\([^)]*\)", lambda m: m.group(0).replace(",", "\x00").replace(";", "\x01"), text)
        for part in SEPARATORS.split(text):
            part = part.replace("\x00", ",").replace("\x01", ";")
            part = part.strip(" .–-")
            if part.count("(") != part.count(")"):
                part = part.strip("()")
            if 1 < len(part) <= 50 and not part.isdigit():
                items.append(part)
    seen, out = set(), []
    for it in items:
        if it.lower() not in seen:
            seen.add(it.lower())
            out.append(it)
    return out[:60]


HEADER_SPLIT = re.compile(r"\s*[|·•–—]\s*")


def _segments(header: list[Line]) -> list[tuple[int, Line, str]]:
    """Header lines cut at separators: "Camille Martin | Systems Engineer"."""
    out = []
    for i, line in enumerate(header[:8]):
        for part in HEADER_SPLIT.split(line.text):
            if part.strip():
                out.append((i, line, part.strip()))
    return out


def _name(header: list[Line], body_size: float) -> str:
    best, best_score = "", 0.0
    for i, line, text in _segments(header):
        words = text.split()
        if not 2 <= len(words) <= 4 or NOT_A_NAME.search(text) or EMAIL.search(text) or any(c.isdigit() for c in text):
            continue
        if not all(re.fullmatch(r"[A-ZÀ-Ý][\wÀ-ÿ'.-]*", w) for w in words):
            continue
        if TITLE_WORDS.search(text) or _section_role(text):
            continue
        score = 1.0 + (line.size / body_size if body_size else 1) + (0.5 if line.bold else 0) + (1.0 - i * 0.1)
        if score > best_score:
            best, best_score = text, score
    return best


def _entries(lines: list[Line], kind: str) -> list[dict]:
    """Experience or education entries, anchored on date ranges."""
    entries: list[dict] = []
    texts = [l.text for l in lines]
    for i, text in enumerate(texts):
        m = DATE_RANGE.search(text)
        if not m:
            continue
        dates = m.group(0).strip()
        rest = (text[:m.start()] + " " + text[m.end():]).strip(" ,|–-:·")
        # Candidate lines for title and organisation: the rest of the date
        # line, the line before and the line after (not bullets, no dates).
        around = [rest] if rest else []
        for j in (i - 1, i + 1, i - 2):
            if 0 <= j < len(texts) and not DATE_RANGE.search(texts[j]) and not texts[j].lstrip().startswith(BULLET_START):
                if len(texts[j]) <= 90:
                    around.append(texts[j].strip(" ,|–-:·"))
        # Icons read as one stray letter ("z" for a building glyph) are noise.
        around = [a for a in around if len(a.strip()) > 2][:3]
        words = TITLE_WORDS if kind == "experience" else DEGREE_WORDS
        org_words = None if kind == "experience" else SCHOOL_WORDS
        title = next((a for a in around if words.search(a)), around[0] if around else "")
        others = [a for a in around if a != title]
        org = next((a for a in others if org_words and org_words.search(a)), others[0] if others else "")
        if not org and title.count(",") >= 1:  # "Job title, Company, City" on one line
            parts = [x.strip() for x in title.split(",")]
            t = next((x for x in parts if words.search(x)), parts[0])
            rest = [x for x in parts if x != t]
            title, org = t, rest[0] if rest else ""
        entries.append({"title": title[:120], "organization": org[:120], "dates": dates[:40]})
    # A date with no title around it was read apart from its position (a
    # column of dates read as one block). If the wording finds more positions
    # than the dates do, trust the wording and leave the dates out.
    entries = [e for e in entries if e["title"]]
    undated = _undated_entries(texts, kind)
    if len(undated) > len(entries):
        entries = undated
    # One entry per date range; drop duplicates (a range repeated on two lines).
    seen, out = set(), []
    for e in entries:
        key = (e["title"].lower(), e["dates"])
        if key not in seen:
            seen.add(key)
            out.append(e)
    return out[:30]


def _undated_entries(texts: list[str], kind: str) -> list[dict]:
    """Entries recognised by their wording only: what a parser can still do
    when the dates are read somewhere else (a right-hand column, say)."""
    words = TITLE_WORDS if kind == "experience" else DEGREE_WORDS
    plain = [t for t in texts if not t.lstrip().startswith(BULLET_START) and len(t) <= 90]
    entries = []
    for i, text in enumerate(plain):
        if not words.search(text):
            continue
        parts = [p.strip() for p in re.split(r",\s*", text, maxsplit=1)]
        if len(parts) == 2:  # "Company, Job title" on one line
            title = next((p for p in parts if words.search(p)), parts[1])
            org = parts[0] if title == parts[1] else parts[1]
        else:
            title = text
            neighbours = [plain[j] for j in (i - 1, i + 1) if 0 <= j < len(plain) and not words.search(plain[j])]
            org = neighbours[0] if neighbours else ""
        entries.append({"title": title[:120], "organization": org[:120], "dates": ""})
    return entries


def parse_profile(path: str, max_pages: int) -> dict:
    lines = _lines(path, max_pages)
    if not lines:
        return {"fields": {}, "sections": [], "experience": [], "education": [], "skills": [], "languages": [],
                "completeness": 0}
    body_size = statistics.median(l.size for l in lines) or 10.0

    # Split into sections.
    sections: list[tuple[str, str, list[Line]]] = [("header", "", [])]
    for line in lines:
        role = _is_heading(line, body_size)
        if role:
            sections.append((role, line.text, []))
        else:
            sections[-1][2].append(line)
    by_role: dict[str, list[Line]] = {}
    for role, _, content in sections:
        by_role.setdefault(role, []).extend(content)

    header = by_role.get("header", [])
    all_text = "\n".join(l.text for l in lines)
    header_text = "\n".join(l.text for l in header + by_role.get("contact", []))

    name = _name(header, body_size)
    email = EMAIL.search(header_text) or EMAIL.search(all_text)
    phone = PHONE.search(header_text) or PHONE.search(all_text)
    location = POSTCODE_CITY.search(header_text) or CITY_COUNTRY.search(header_text)
    links = []
    for m in URL.finditer(header_text):
        link = m.group(0)
        if "@" not in link and not (email and link in email.group(0)) and link not in links:
            links.append(link)
    headline = ""
    for _, _, t in _segments(header):
        if t == name or EMAIL.search(t) or PHONE.search(t) or URL.search(t) or len(t) > 90:
            continue
        if TITLE_WORDS.search(t) or (2 <= len(t.split()) <= 10 and not any(c.isdigit() for c in t)):
            headline = t
            break

    profile = {
        "fields": {
            "name": name,
            "headline": headline[:120],
            "email": email.group(0) if email else "",
            "phone": phone.group(0).strip() if phone else "",
            "location": location.group(0) if location else "",
            "links": links[:5],
        },
        "sections": [{"role": role, "title": title[:60]} for role, title, _ in sections if role != "header"],
        "experience": _entries(by_role.get("experience", []), "experience"),
        "education": _entries(by_role.get("education", []), "education"),
        "skills": _split_items([l.text for l in by_role.get("skills", [])]),
        "languages": _split_items([l.text for l in by_role.get("languages", [])])[:12],
    }
    # Dates read on their own lines, away from any position: the classic
    # right-hand column problem.
    orphan = [l.text for l in lines if DATE_RANGE.fullmatch(l.text.strip())]
    undated = [e for e in profile["experience"] + profile["education"] if not e["dates"]]
    profile["detached_dates"] = orphan[:8] if undated else []
    filled = [bool(name), bool(email), bool(phone), bool(location), bool(profile["experience"]),
              bool(profile["education"]), bool(profile["skills"])]
    profile["completeness"] = round(100 * sum(filled) / len(filled))
    return profile
