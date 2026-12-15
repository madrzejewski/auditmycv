"""Rule-based field extraction, the way a classic ATS does it.

Older and simpler ATS (and the first pass of most modern ones) do not
understand a CV: they run patterns over the extracted text. This module shows
what such patterns find. Everything is a regular expression over plain text:
no layout, no model. French and English.

Output: one JSON-able dict, every list capped, every string short.
"""

import re
import unicodedata
from datetime import date

CAP = 12


def _short(value: str, n: int = 120) -> str:
    return " ".join(value.split())[:n]


# --- contact ----------------------------------------------------------------------
EMAIL = re.compile(r"(?<![\w.+-])[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9-]{1,63}(?:\.[A-Za-z0-9-]{1,63})*\.[A-Za-z]{2,24}(?![\w-])")
# French numbers (06 12 34 56 78, +33 6 12 34 56 78, 06.12.34.56.78) and
# international ones (+44 20 7946 0958, +1 (415) 555-0100).
PHONE_FR = re.compile(r"(?<![\d+])(?:(?:\+|00)33\s?\(?0?\)?\s?|0)[1-9](?:[\s.-]?\d{2}){4}(?!\d)")
PHONE_INTL = re.compile(r"(?<![\d+])(?:\+|00)(?!33)\d{1,3}[\s.-]?\(?\d{1,4}\)?(?:[\s.-]?\d{2,4}){2,4}(?!\d)")
URL = re.compile(r"(?i)\b(?:https?://|www\.)[^\s<>()\"']{3,120}|\b(?:linkedin\.com|github\.com|gitlab\.com)/[^\s<>()\"']{2,100}")
# Postal code + city: "75011 Paris", "69003 Lyon", "Lyon (69)".
POSTAL_CITY = re.compile(r"\b(?:0[1-9]|[1-8]\d|9[0-8])\d{3}\s+[A-ZÀ-Ý][A-Za-zÀ-ÿ'-]+(?:[\s-][A-ZÀ-Ý][A-Za-zÀ-ÿ'-]+){0,3}")

# --- dates ------------------------------------------------------------------------
MONTHS = {
    "jan": 1, "janv": 1, "january": 1, "janvier": 1, "feb": 2, "fev": 2, "fevr": 2, "february": 2, "fevrier": 2,
    "mar": 3, "march": 3, "mars": 3, "apr": 4, "avr": 4, "april": 4, "avril": 4, "may": 5, "mai": 5,
    "jun": 6, "june": 6, "juin": 6, "jul": 7, "juil": 7, "july": 7, "juillet": 7, "aug": 8, "aou": 8,
    "august": 8, "aout": 8, "sep": 9, "sept": 9, "september": 9, "septembre": 9, "oct": 10, "october": 10,
    "octobre": 10, "nov": 11, "november": 11, "novembre": 11, "dec": 12, "december": 12, "decembre": 12,
}
_MONTH = r"(?:janv(?:ier)?|f[ée]vr?(?:ier)?|mars|avr(?:il)?|mai|juin|juil(?:let)?|ao[uû]t|sept(?:embre)?|oct(?:obre)?|nov(?:embre)?|d[ée]c(?:embre)?|jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sep(?:tember)?|october|november|december)\.?"
_POINT = rf"(?:(?:{_MONTH})\s+(?:19|20)\d{{2}}|(?:0?[1-9]|1[0-2])[/.-](?:19|20)\d{{2}}|(?:19|20)\d{{2}})"
_NOW = r"(?:aujourd['’]hui|ce jour|pr[ée]sent|present|now|current|actuel(?:lement)?|en cours|today|ongoing)"
DATE_RANGE = re.compile(rf"(?i)(?:depuis|since)\s+(?P<since>{_POINT})|(?P<start>{_POINT})\s*(?:[-–—]|à|to|au|a)\s*(?P<end>{_POINT}|{_NOW})")


def _fold(text: str) -> str:
    return "".join(c for c in unicodedata.normalize("NFD", text) if unicodedata.category(c) != "Mn").casefold()


def _point(value: str) -> tuple[int, int] | None:
    """'03/2021', 'mars 2021', '2021' -> (2021, 3); a year alone counts as January."""
    v = _fold(value).strip(". ")
    m = re.fullmatch(r"(\d{1,2})[/.-](\d{4})", v)
    if m:
        return int(m.group(2)), int(m.group(1))
    m = re.fullmatch(r"([a-z]+)\.?\s+(\d{4})", v)
    if m:
        month = MONTHS.get(m.group(1)) or MONTHS.get(m.group(1)[:4]) or MONTHS.get(m.group(1)[:3])
        return (int(m.group(2)), month) if month else None
    m = re.fullmatch(r"(\d{4})", v)
    return (int(m.group(1)), 1) if m else None


def date_ranges(text: str, today: date | None = None) -> list[dict]:
    today = today or date.today()
    out = []
    for m in DATE_RANGE.finditer(text):
        start_raw = m.group("since") or m.group("start")
        end_raw = m.group("end") or "now"
        start = _point(start_raw)
        end = (today.year, today.month) if re.fullmatch(_NOW, end_raw, re.IGNORECASE) or end_raw == "now" else _point(end_raw)
        if not start or not end or end < start or start[0] < 1950 or end[0] > today.year + 1:
            continue
        out.append({"raw": _short(m.group(0), 60), "start": f"{start[0]:04d}-{start[1]:02d}", "end": f"{end[0]:04d}-{end[1]:02d}",
                    "current": end == (today.year, today.month)})
    return out[:30]


def experience_months(ranges: list[dict]) -> int:
    """Months covered by the ranges, overlaps counted once (what an ATS sums)."""
    months = set()
    for r in ranges:
        y0, m0 = map(int, r["start"].split("-"))
        y1, m1 = map(int, r["end"].split("-"))
        for k in range(y0 * 12 + m0, y1 * 12 + m1 + 1):
            months.add(k)
    return len(months)


# --- education, languages, licence -----------------------------------------------
DEGREES = [  # (pattern, label, level: years after the baccalaureate)
    (r"\b(?:doctorat|ph\.?\s?d|doctorate)\b", "Doctorat / PhD", 8),
    (r"\bmba\b", "MBA", 5),
    (r"\b(?:master|mast[eè]re|msc|m\.sc|mba|dess|dea)\b", "Master", 5),
    (r"\b(?:dipl[oô]me d['’]ing[ée]nieur|[ée]cole d['’]ing[ée]nieurs?|engineering degree|ing[ée]nieur dipl[oô]m[ée])\b", "Ingénieur", 5),
    (r"\bbac\s?\+\s?([2-8])\b", "Bac+{n}", None),
    (r"\b(?:licence(?: pro(?:fessionnelle)?)?|bachelor(?:['’]s)?(?: degree)?|b\.?sc|but)\b", "Licence / Bachelor", 3),
    (r"\b(?:bts|dut|deug)\b", "BTS / DUT", 2),
    (r"\b(?:baccalaur[ée]at|bac (?:s|es|l|pro|stmg|sti2d|g[ée]n[ée]ral)|high school diploma|a-levels?)\b", "Baccalauréat", 0),
    (r"\b(?:cap|bep)\b", "CAP / BEP", -1),
]
LANGUAGES = {
    "français": r"fran[cç]ais|french", "anglais": r"anglais|english", "espagnol": r"espagnol|spanish|espa[nñ]ol",
    "allemand": r"allemand|german|deutsch", "italien": r"italien|italian|italiano", "portugais": r"portugais|portuguese",
    "chinois": r"chinois|mandarin|chinese", "arabe": r"arabe|arabic", "japonais": r"japonais|japanese",
    "russe": r"russe|russian", "néerlandais": r"n[ée]erlandais|dutch", "polonais": r"polonais|polish",
}
LEVEL = re.compile(r"(?i)\b(?:[ABC][12]\b|natif|native|langue maternelle|mother tongue|bilingue|bilingual|courant|fluent|"
                   r"professionnel|professional|interm[ée]diaire|intermediate|notions?|basic|scolaire|toeic\s*:?\s*\d{3}|"
                   r"toefl\s*:?\s*\d{2,3}|ielts\s*:?\s*\d(?:[.,]\d)?|cambridge\s+\w+|dele\s+\w+|goethe\s+\w+)")
LICENCE = re.compile(r"(?i)\b(?:permis\s+(?:de conduire\s+)?[ABCDE]\b|permis\s+de\s+conduire|driving licen[cs]e|driver['’]s licen[cs]e|v[ée]hicul[ée])")

# --- personal data an employer should not need ----------------------------------
PERSONAL = {
    "birth": r"(?i)\b(?:n[ée]e?\s+le\s+\d|date de naissance|born on|date of birth|DOB\b)",
    "age": r"(?i)\b(?:[1-6]\d)\s?ans\b(?![^\n]{0,30}(?:d['’]exp|exp[ée]rience))|\b(?:age|âge)\s*:\s*\d{2}\b",
    "family": r"(?i)\b(?:mari[ée]e?|c[ée]libataire|divorc[ée]e?|pacs[ée]e?|veuf|veuve|single|married|\d\s+enfants?|\d\s+children)\b",
    "nationality": r"(?i)\b(?:nationalit[ée]|nationality)\b",
    "ssn": r"\b[12]\s?\d{2}\s?(?:0[1-9]|1[0-2])\s?(?:\d{2}|2[AB])\s?\d{3}\s?\d{3}(?:\s?\d{2})?\b",
}


def extract(text: str, today: date | None = None) -> dict:
    """Every field a pattern-based ATS would fill in from this text."""
    folded = _fold(text)
    emails = list(dict.fromkeys(m.group(0) for m in EMAIL.finditer(text)))
    phones = list(dict.fromkeys(_short(m.group(0), 30) for m in list(PHONE_FR.finditer(text)) + list(PHONE_INTL.finditer(text))))
    links = list(dict.fromkeys(_short(m.group(0).rstrip(".,;"), 120) for m in URL.finditer(text)))
    ranges = date_ranges(text, today)
    degrees = []
    for pattern, label, level in DEGREES:
        for m in re.finditer(pattern, folded):
            if label == "Bac+{n}":
                n = int(m.group(1))
                degrees.append({"label": f"Bac+{n}", "level": n})
            else:
                degrees.append({"label": label, "level": level})
    seen, uniq_degrees = set(), []
    for d in sorted(degrees, key=lambda d: -(d["level"] if d["level"] is not None else -9)):
        if d["label"] not in seen:
            seen.add(d["label"])
            uniq_degrees.append(d)
    languages = []
    lines = text.splitlines()
    for name, pattern in LANGUAGES.items():
        for line in lines:
            m = re.search(rf"(?i)\b(?:{pattern})\b", line)
            if m:
                # The level written right after the language ("Anglais : C1", "English (fluent)").
                level = LEVEL.search(line[m.end():m.end() + 50])
                languages.append({"name": name, "level": _short(level.group(0), 30) if level else ""})
                break
    personal = [key for key, pattern in PERSONAL.items() if re.search(pattern, text)]
    months = experience_months(ranges)
    return {
        "emails": emails[:CAP],
        "phones": phones[:CAP],
        "links": {
            "linkedin": [u for u in links if "linkedin.com" in u.lower()][:3],
            "github": [u for u in links if "github.com" in u.lower() or "gitlab.com" in u.lower()][:3],
            "other": [u for u in links if not re.search(r"(?i)linkedin\.com|github\.com|gitlab\.com", u)][:5],
        },
        "locations": list(dict.fromkeys(_short(m.group(0), 60) for m in POSTAL_CITY.finditer(text)))[:5],
        "date_ranges": ranges,
        "experience_months": months,
        "degrees": uniq_degrees[:6],
        "highest_degree": uniq_degrees[0]["label"] if uniq_degrees else "",
        "languages": languages[:8],
        "driving_licence": bool(LICENCE.search(text)),
        "personal_data": personal,
    }
