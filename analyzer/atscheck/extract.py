"""Reads a PDF the way an ATS would: its text, its fonts, its properties.

No one knows exactly how each ATS parses a PDF: there are many, and they do
not publish their parsers. What we can do is look at what common text
extractors get from the file. Three of them, written independently:

- pdftotext (poppler, C++), the reference of most Linux tools;
- pdfminer.six (Python), which guesses text blocks from the layout;
- pypdf (Python), which follows the order of the PDF's content stream.

If the three read a clean text, in a sensible order, an ATS probably does too.
"""

import re
import subprocess
from dataclasses import dataclass, field

TIMEOUT = 30  # seconds, per tool: a malformed PDF must not hang the checker


@dataclass
class Extraction:
    name: str
    text: str = ""
    error: str = ""


@dataclass
class Font:
    name: str
    type: str
    embedded: bool
    unicode: bool


@dataclass
class PdfFacts:
    path: str
    extractions: list[Extraction] = field(default_factory=list)
    layout_text: str = ""
    fonts: list[Font] = field(default_factory=list)
    info: dict[str, str] = field(default_factory=dict)

    @property
    def main_text(self) -> str:
        """pdftotext's text: the reference for the checks that need one text."""
        return self.extractions[0].text if self.extractions else ""


def _run(*args: str) -> str:
    result = subprocess.run(args, capture_output=True, text=True, timeout=TIMEOUT, check=True)
    return result.stdout


def pdftotext(path: str, layout: bool = False) -> str:
    return _run("pdftotext", "-enc", "UTF-8", *(["-layout"] if layout else []), path, "-")


def pdfminer_text(path: str) -> str:
    from pdfminer.high_level import extract_text

    return extract_text(path)


def pypdf_text(path: str) -> str:
    from pypdf import PdfReader

    return "\n".join(page.extract_text() or "" for page in PdfReader(path).pages)


def fonts(path: str) -> list[Font]:
    """pdffonts: one line per font. Columns are fixed-width, the name may be
    missing (Type 3 fonts), so the line is read from its right end:
    ... type encoding emb sub uni object ID"""
    found = []
    for line in _run("pdffonts", path).splitlines()[2:]:
        parts = line.split()
        if len(parts) < 7:
            continue
        emb, uni = parts[-5], parts[-3]
        # The type can be two words ("Type 1C", "CID TrueType"): take what is
        # left of the encoding, after the name.
        type_match = re.search(r"(Type 1C?|Type 3|TrueType|CID Type 0C?|CID TrueType|Type 1 \(OT\)|CID Type 0 \(OT\))", line)
        found.append(Font(
            name=parts[0] if not line.startswith(" ") else "(unnamed)",
            type=type_match.group(1) if type_match else "?",
            embedded=emb == "yes",
            unicode=uni == "yes",
        ))
    return found


def info(path: str) -> dict[str, str]:
    """pdfinfo: Title, Author, Subject, Pages, Producer..."""
    result = {}
    for line in _run("pdfinfo", "-enc", "UTF-8", path).splitlines():
        key, _, value = line.partition(":")
        result[key.strip()] = value.strip()
    return result


def read_pdf(path: str) -> PdfFacts:
    facts = PdfFacts(path=path)
    for name, extractor in (("pdftotext", pdftotext), ("pdfminer.six", pdfminer_text), ("pypdf", pypdf_text)):
        try:
            facts.extractions.append(Extraction(name, extractor(path)))
        except Exception as error:  # one broken extractor is a finding, not a crash
            facts.extractions.append(Extraction(name, error=f"{type(error).__name__}: {error}"))
    try:
        facts.layout_text = pdftotext(path, layout=True)
        facts.fonts = fonts(path)
        facts.info = info(path)
    except (subprocess.SubprocessError, OSError) as error:
        facts.info = {"error": str(error)}
    return facts
