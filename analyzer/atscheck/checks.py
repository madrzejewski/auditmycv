"""The checks, each one a plain function of what was extracted.

Every finding says what was seen and why it matters. The levels:
- fail: an ATS will very likely miss information (no text, no email...);
- warn: a risk that depends on the ATS (icons, columns, ligatures...);
- ok:   checked, nothing to report.
These are heuristics, not the scoring of any real ATS.
"""

import os
import re
import unicodedata
from collections import Counter
from dataclasses import dataclass, field

from .extract import PdfFacts


@dataclass
class Finding:
    level: str  # ok, warn, fail
    title: str
    detail: str = ""
    samples: list[str] = field(default_factory=list)


EMAIL = re.compile(r"[\w.+-]+@[\w-]+(\.[\w-]+)+")
PHONE = re.compile(r"(?<![\w])(\+?\d[\d .()/-]{7,}\d)(?![\w])")
PRIVATE_USE = re.compile(r"[\uE000-\uF8FF]")  # where icon fonts put their glyphs
LIGATURES = re.compile(r"[\uFB00-\uFB06]")  # ﬀ ﬁ ﬂ ﬃ ﬄ ﬅ ﬆ
# A ligature alone between spaces is not a word: an icon that an extractor
# mapped to whatever character its font table said (pdfminer reads moderncv's
# envelope as "ﬂ").
LONE_LIGATURE = re.compile(r"(?:^|\s)[\uFB00-\uFB06](?:\s|$)")
# A bullet alone on its line: detached from the text it introduces.
# An icon read as some other character, just before a contact detail:
# "¯ name@example.com", "= +33 6...", or a glyph name ("/linkedin-in name").
ICON_PREFIX = re.compile(r"^(?:[^\w\s(\[\"'«]{1,2}|/[a-z][a-z0-9-]+|\(cid:\d+\))\s+(?=\S*(?:@|www\.|https?:|\+?\d{2}|[a-z0-9-]{3,}$))",
                         re.IGNORECASE)
LONE_BULLET = re.compile(r"^\s*[•◦○●▪■□◆◇►▸‣⁃∙·*–-]\s*$")

# Section titles an ATS looks for (English and French), by role.
SECTIONS = {
    "experience": r"(professional |work )?experience|employment( history)?|work history|exp[ée]riences?( professionnelles?)?|parcours professionnel",
    "education": r"education|academic background|formations?|dipl[ôo]mes?|[ée]tudes",
    "skills": r"(technical |key )?skills|competencies|comp[ée]tences( techniques)?|savoir-faire",
}

DATE_STYLES = {
    "month name and year (Jan 2020)": r"\b(jan|feb|mar|apr|may|jun|jul|aug|sep|sept|oct|nov|dec|janv|févr|fév|mars|avr|mai|juin|juil|août|sept|oct|nov|déc)[a-zé]*\.? \d{4}\b",
    "month/year (01/2020)": r"\b(0?[1-9]|1[0-2])[/.-](19|20)\d{2}\b",
    "year only (2020)": r"\b(19|20)\d{2}\b",
}

STOPWORDS = set("""
a about above after all also an and any are as at be been being but by can could do does
for from had has have having he her here his how i if in into is it its just more most
must no not of on or our out over own same she should so some such than that the their them
then there these they this those through to too under until up very was we were what when
where which while who whom why will with would you your yours experience work working team
teams years year strong knowledge ability skills skill good great new role job candidate
au aux avec ce ces dans de des du elle en et eux il ils je la le les leur lui ma mais me
même mes moi mon ne nos notre nous on ou par pas pour qu que qui sa se ses son sur ta te
tes toi ton tu un une vos votre vous être avoir est sont été très plus bien ainsi afin
poste équipe équipes ans expérience profil mission missions vous nous sein
""".split())


def _lines(text: str) -> list[str]:
    return [line.strip() for line in text.splitlines() if line.strip()]


def _normalize(text: str) -> str:
    """What a tolerant parser would compare: ligatures split, case folded."""
    return unicodedata.normalize("NFKC", text).casefold()


def _heading_positions(text: str) -> dict[str, int]:
    """Line index of the first line that is a section title, per role."""
    positions = {}
    for index, line in enumerate(_lines(text)):
        cleaned = re.sub(r"[^\w\s'-]", "", line).strip()
        for role, pattern in SECTIONS.items():
            if role not in positions and re.fullmatch(pattern, cleaned, re.IGNORECASE):
                positions[role] = index
    return positions


def check_text_layer(facts: PdfFacts) -> Finding:
    size = len(facts.main_text.strip())
    if size < 200:
        return Finding("fail", "Almost no text in the PDF",
                       f"{size} characters extracted. A scanned CV or text turned into outlines is an image to an ATS: "
                       "export a PDF with real text.")
    return Finding("ok", "The PDF has a text layer", f"{size} characters extracted by pdftotext.")


def check_extractors(facts: PdfFacts) -> Finding:
    broken = [e for e in facts.extractions if e.error or len(e.text.strip()) < 50]
    if broken:
        return Finding("warn", "An extractor failed on this PDF",
                       "Some parsers get no text from it: a structural problem that some ATS may share.",
                       [f"{e.name}: {e.error or 'no text'}" for e in broken])
    return Finding("ok", "Three extractors read the file", ", ".join(e.name for e in facts.extractions))


def check_pages(facts: PdfFacts) -> Finding:
    pages = int(facts.info.get("Pages", "0") or 0)
    if pages > 2:
        return Finding("warn", f"{pages} pages",
                       "Most CVs fit in one or two pages; the person reading after the ATS will thank you.")
    return Finding("ok", f"{pages} page{'s' if pages > 1 else ''}")


def check_fonts(facts: PdfFacts) -> Finding:
    problems = []
    for font in facts.fonts:
        if font.type == "Type 3":
            problems.append(f"{font.name}: Type 3 (bitmap font, text often extracted badly)")
        if not font.embedded:
            problems.append(f"{font.name}: not embedded")
        if not font.unicode:
            problems.append(f"{font.name}: no Unicode mapping (its characters may extract as garbage)")
    if problems:
        return Finding("warn", "Font problems", "Wanted: embedded Type 1, TrueType or OpenType fonts with a "
                       "Unicode table (pdffonts: emb=yes, uni=yes). With pdfLaTeX: \\usepackage{lmodern}, "
                       "\\input{glyphtounicode} and \\pdfgentounicode=1.", problems)
    return Finding("ok", "Fonts embedded, with a Unicode table", f"{len(facts.fonts)} fonts (pdffonts).")


def check_strange_characters(facts: PdfFacts) -> list[Finding]:
    findings = []
    icons, replacement, cids = [], [], []
    for extraction in facts.extractions:
        for line in _lines(extraction.text):
            if PRIVATE_USE.search(line) or LONE_LIGATURE.search(line) or ICON_PREFIX.match(line):
                icons.append(f"{extraction.name}: {line!r}")
            if "�" in line:
                replacement.append(f"{extraction.name}: {line!r}")
            if "(cid:" in line:
                cids.append(f"{extraction.name}: {line!r}")
    if replacement:
        findings.append(Finding("fail", "Unreadable characters (�)",
                                "Characters with no known meaning: often an emoji or a symbol missing from the font.",
                                replacement[:8]))
    if icons or cids:
        findings.append(Finding("warn", "Icons extracted as meaningless characters",
                                "Icon fonts (Font Awesome...) have no standard character behind their glyphs, so each "
                                "extractor improvises. Write the word instead (\"Email: \") or give the icon an "
                                "ActualText. moderncv: \\renewcommand*{\\emailsymbol}{Email:~}; RenderCV: "
                                "design.header.connections.show_icons: false.",
                                (icons + cids)[:8]))
    if not (replacement or icons or cids):
        findings.append(Finding("ok", "No icon or unknown character in the text"))
    return findings


def check_ligatures(facts: PdfFacts) -> Finding:
    found = [f"{e.name}: {line!r}" for e in facts.extractions for line in _lines(e.text)
             if LIGATURES.search(LONE_LIGATURE.sub(" ", line))]
    if found:
        return Finding("warn", "Ligatures extracted as single characters",
                       "\"ﬁ\" (U+FB01) instead of \"fi\": \"certiﬁcation\" may not match the keyword \"certification\". "
                       "Some fonts map their ligature glyphs to these characters even with \\pdfgentounicode=1: "
                       "disable f-ligatures (microtype: \\DisableLigatures[f]{encoding=*}) or change the font.",
                       found[:8])
    return Finding("ok", "No ligature characters")


def check_bullets(facts: PdfFacts) -> Finding:
    lone = [f"{e.name}: line {i + 1} is only {line!r}"
            for e in facts.extractions for i, line in enumerate(_lines(e.text)) if LONE_BULLET.match(line)]
    if lone:
        return Finding("warn", "Bullets detached from their text",
                       "The bullet is read on a line of its own, before or after the text it belongs to. "
                       "A parser that works line by line sees lines that mean nothing. Use a plain dash: "
                       "\\renewcommand*{\\labelitemi}{--}.", lone[:8])
    return Finding("ok", "Bullets stay with their text")


def check_contact(facts: PdfFacts) -> list[Finding]:
    findings = []
    for label, pattern, level in (("email address", EMAIL, "fail"), ("phone number", PHONE, "warn")):
        seen_by = [e.name for e in facts.extractions if pattern.search(e.text)]
        if not seen_by:
            findings.append(Finding(level, f"No {label} found",
                                    f"None of the extractors found an {label}. It may be in an image, in a header, "
                                    "or broken by icons and spacing."))
        elif len(seen_by) < len(facts.extractions):
            findings.append(Finding("warn", f"The {label} is only found by some extractors", "Found by " + ", ".join(seen_by)))
        else:
            value = pattern.search(facts.main_text)
            findings.append(Finding("ok", f"The {label} is found", value.group(0) if value else ""))
    return findings


def check_sections(facts: PdfFacts) -> list[Finding]:
    positions = _heading_positions(facts.main_text)
    findings = []
    missing = [role for role in SECTIONS if role not in positions]
    if missing:
        findings.append(Finding("warn", "Usual section titles not found: " + ", ".join(missing),
                                "ATS look for the usual words: Experience, Education, Skills (Expérience, Formation, "
                                "Compétences), alone on their line. \"My journey\" is not one of them."))
    else:
        findings.append(Finding("ok", "Usual section titles found", ", ".join(positions)))

    # Do the extractors read the sections in the same order?
    orders = {}
    for extraction in facts.extractions:
        found = _heading_positions(extraction.text)
        orders[extraction.name] = [role for role, _ in sorted(found.items(), key=lambda item: item[1])]
    distinct = {tuple(order) for order in orders.values() if order}
    if len(distinct) > 1:
        findings.append(Finding("warn", "The extractors read the sections in different orders",
                                "Columns or floating blocks: each parser rebuilds the page differently.",
                                [f"{name}: {' → '.join(order)}" for name, order in orders.items()]))
    return findings


def check_label_columns(facts: PdfFacts) -> Finding:
    """moderncv-like layouts put labels in a narrow left column. Some extractors
    read that column on its own: "Systems / Web / Automation", then the values.
    Seen as a run of short label lines followed by a run of value lines."""
    headings = set(_heading_positions(facts.main_text).values())
    lines = [line for index, line in enumerate(_lines(facts.main_text))
             if index not in headings and not (line.isupper() and len(line) > 3)]
    samples = []
    i = 0
    while i < len(lines):
        start = i
        while i < len(lines) and re.fullmatch(r"[A-Za-zÀ-ÿ&' -]{2,30}", lines[i]) and len(lines[i].split()) <= 3:
            i += 1
        labels = lines[start:i]
        if len(labels) >= 3:
            values = lines[i:i + len(labels)]
            if sum(1 for value in values if "," in value or len(value.split()) > 3) >= len(labels) - 1:
                samples.append(" / ".join(labels) + "  ⟶  then  ⟶  " + " / ".join(values))
        i = max(i, start + 1)
    if samples:
        return Finding("warn", "Labels read apart from their values",
                       "A column of short items (labels, places, dates) is extracted as one block, then the values "
                       "it belongs to: nothing says that \"Ansible, Git\" goes with \"Automation\". Write them on "
                       "the same line, in the same column: \"Automation: Ansible, Git\".", samples[:4])
    return Finding("ok", "Labels stay next to their values")


def check_dates(facts: PdfFacts) -> Finding:
    text = facts.main_text
    counts, examples = Counter(), {}
    remaining = text
    for style, pattern in DATE_STYLES.items():
        matches = list(re.finditer(pattern, remaining, re.IGNORECASE))
        if matches:
            counts[style] = len(matches)
            start = remaining.rfind("\n", 0, matches[0].start()) + 1
            end = remaining.find("\n", matches[0].end())
            examples[style] = remaining[start:end if end != -1 else None].strip()
            remaining = re.sub(pattern, " ", remaining, flags=re.IGNORECASE)
    if not counts:
        return Finding("warn", "No dates found", "An ATS builds a timeline from the dates of each position.")
    # Years alone next to a more precise style are usually ranges like "2020 – 2024" mixed with "Jan 2020".
    if len(counts) > 1:
        return Finding("warn", "Several date formats",
                       "Pick one and use it everywhere: \"2020 – 2024\" or \"01/2020 – 06/2024\".",
                       [f"{style}: {count}, e.g. \"{examples[style]}\"" for style, count in counts.items()])
    style = next(iter(counts))
    return Finding("ok", "One date format", f"{style}: {counts[style]} dates")


def check_metadata(facts: PdfFacts) -> Finding:
    title, subject = facts.info.get("Title", ""), facts.info.get("Subject", "")
    if not title:
        return Finding("warn", "The PDF has no title",
                       "Some ATS and every PDF viewer show it. LaTeX: \\hypersetup{pdftitle={First Last - CV}}.")
    return Finding("ok", "PDF properties", f"Title: {title}" + (f" | Subject: {subject}" if subject else ""))


def check_filename(filename: str) -> Finding:
    stem = os.path.splitext(os.path.basename(filename))[0]
    if re.search(r"(final|draft|copy|copie|untitled|document|^cv$|^resume$|v\d+$|\(\d\))", stem, re.IGNORECASE):
        return Finding("warn", f"File name: {os.path.basename(filename)}",
                       "Recruiters receive a hundred \"cv-final.pdf\". First-Last-CV.pdf says what it is.")
    return Finding("ok", f"File name: {os.path.basename(filename)}")


def check_keywords(facts: PdfFacts, keywords: list[str], job_text: str) -> list[Finding]:
    """Which words of the job ad are in the CV. A rough hint: a real ATS may
    use synonyms, skills taxonomies, or nothing like this at all."""
    cv = _normalize(facts.main_text)
    findings = []
    candidates = [k.strip() for k in keywords if k.strip()]
    if job_text.strip():
        words = re.findall(r"[A-Za-zÀ-ÿ][A-Za-zÀ-ÿ0-9+#./-]*[A-Za-z0-9+#]", job_text)
        # Names of tools and technologies: a capital letter past the first
        # word of a sentence, a digit, or + and # (C++, C#). Plain lowercase
        # words ("looking", "platform") say little about a match.
        technical = [w for w in words if re.search(r"[A-Z0-9+#]", w) and w.casefold() not in STOPWORDS and len(w) > 1]
        frequent = Counter(technical)
        for word, _ in frequent.most_common(40):
            if word.casefold() not in {c.casefold() for c in candidates}:
                candidates.append(word)
    if not candidates:
        return findings
    present, absent = [], []
    for keyword in candidates:
        pattern = r"(?<![\w])" + re.escape(_normalize(keyword)) + r"(?![\w])"
        (present if re.search(pattern, cv) else absent).append(keyword)
    level = "ok" if len(present) >= 0.6 * len(candidates) else "warn"
    findings.append(Finding(level, f"Keywords: {len(present)} of {len(candidates)} found in the CV",
                            "Only add the ones that are true. A word found in the ad and in your experience, written "
                            "the same way (\"Kubernetes\", not only \"container orchestration\"), is easier to match.",
                            [f"found: {', '.join(present) or '-'}", f"missing: {', '.join(absent) or '-'}"]))
    return findings


def run_checks(facts: PdfFacts, filename: str, keywords: list[str] | None = None, job_text: str = "") -> list[Finding]:
    findings = [check_text_layer(facts)]
    if findings[0].level == "fail":
        return findings + [check_fonts(facts), check_metadata(facts)]
    findings += [check_extractors(facts), check_pages(facts), check_fonts(facts)]
    findings += check_strange_characters(facts)
    findings += [check_ligatures(facts), check_bullets(facts)]
    findings += check_contact(facts)
    findings += check_sections(facts)
    findings += [check_label_columns(facts), check_dates(facts), check_metadata(facts), check_filename(filename)]
    findings += check_keywords(facts, keywords or [], job_text)
    return findings
