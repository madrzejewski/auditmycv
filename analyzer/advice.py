"""Writing advice: what recruiters look for, as checkable rules.

atscheck checks whether a CV can be *read*. These rules look at what it
*says*, following the advice recruiters and career guides agree on:
results with numbers, action verbs, a title, one or two pages depending on
experience, reverse chronological order, no personal data that has nothing to
do with the job. Heuristics on plain text, French and English: each finding
says what was seen, never a judgement on the person.

Levels: warn (worth fixing), info (a suggestion), ok.
Every finding has a stable code and parameters: the website writes the title
and the advice in the reader's language from them.
"""

import re
import subprocess
from dataclasses import dataclass, field

BULLET = re.compile(r"^\s*(?:[•◦○●▪■□◆◇►▸‣⁃∙·*–—-]|\d+[.)])\s+(?P<body>\S.*)$")
# A result: a percentage, an amount, a multiplier, a count of things.
RESULT = re.compile(
    r"(?i)(?:\d+(?:[.,]\d+)?\s?%|[+-]\s?\d+|\d+(?:[.,]\d+)?\s?(?:k|m|md|bn)?\s?(?:€|\$|£|eur|euros?|dollars?)\b|"
    r"[€$£]\s?\d|x\s?\d+\b|\b\d+\s?x\b|\b\d+\s+(?:clients?|personnes|collaborateurs|utilisateurs|users?|customers?|"
    r"projets?|projects?|serveurs?|servers?|sites?|people|employees|salari[ée]s|[ée]quipes?|teams?|pays|countries|"
    r"magasins?|stores?|commandes?|orders?|ventes?|sales|leads?|tickets?|heures?|hours?|jours?|days?|mois|months?)\b|"
    r"\b(?:r[ée]duit|r[ée]duction|augment[ée]|hausse|baisse|gagn[ée]|[ée]conomis[ée]|doubl[ée]|tripl[ée]|increased|"
    r"reduced|cut|saved|grew|doubled|tripled)\b[^.\n]{0,40}\d)")
DATE_LIKE = re.compile(r"(?i)\b(?:19|20)\d{2}\b|\b\d{1,2}[/.]\d{4}\b")

VERBS_FR = """
accompagn administr am[ée]lior analys anim apport assur automatis b[aâ]t cr[ée] cadr captur certifi
chiffr coach collabor compar con[cç]u concev conduit conduir configur conseill consolid construi contribu
contr[oô]l coordonn d[ée]ploy d[ée]velopp d[ée]fini d[ée]finir dirig document [ée]labor encadr enseign
[ée]tabli [ée]tud [ée]valu fait fais facilit fiabilis form g[ée]r g[ée]n[ée]r identifi impl[ée]ment
industrialis initi int[ée]gr instaur lanc men[ée] mener migr mis(?:e|es)?\b mettre mont n[ée]goci normalis
optimis organis outill pilot planifi pr[ée]par pr[ée]sent produi programm promu promouv publi r[ée]alis
r[ée]dig r[ée]dui r[ée]solu r[ée]soudre recrut refon remplac renforc repens restructur s[ée]curis
sensibilis simplifi standardis structur suivi suivre supervis support test trait transform veill
vend vendu augment baiss divis doubl gagn ouvert ouvr modernis maintenu maintenir maint[ei]n
d[ée]plac pass[ée] r[ée]pond accueill audit budg[ée]t chiffr enseign recrut sourc pr[ée]vu anticip traduit
""".split()
VERBS_EN = """
achiev administer advis analy architect assess automat boost build built chair coach collaborat
conduct configur consolidat coordinat creat cut debug defin deliver deploy design develop direct
document doubl drove drive enabl engineer establish evaluat execut expand facilitat founded generat
grew grow guid handl identif implement improv increas initiat instal integrat introduc launch lead
led maintain manag mentor migrat moderniz monitor negotiat optimi organi oversaw own pilot plann
present produc program publish rais rebuil redesign reduc refactor replac research resolv restructur
review revamp saved scal secur ship simplif sold solv spearhead standardi streamlin strengthen
supervis support test train transform tripl upgrad wrote writ
mov ran run set kept keep made mak took tak help join won win ship hired recruit sourc sold
coordinat captur cleaned prioritiz secured audit forecast budget teach taught speak spoke translat
""".split()
VERB = re.compile(r"(?i)^(?:" + "|".join(VERBS_FR + VERBS_EN) + r")[\wÀ-ÿ]{0,10}\b")
PRONOUN = re.compile(r"(?i)(?:^|[\s(])(?:je|j['’]|moi|mon|ma|mes|i|my|me)(?=[\s'’,.])")
CLICHES = re.compile(r"(?i)\b(?:dynamique|motiv[ée]e?|passionn[ée]e?|polyvalente?|rigoureu(?:x|se)|autonome|"
                     r"force de proposition|esprit d['’][ée]quipe|bon relationnel|sens du relationnel|curieu(?:x|se)|"
                     r"team player|hard[- ]working|self[- ]starter|detail[- ]oriented|go[- ]getter|results[- ]driven|"
                     r"think outside the box|passionate|motivated|dynamic)\b")
SUMMARY_TITLES = re.compile(r"(?i)^\s*(?:profil|profile|r[ée]sum[ée]|summary|[àa] propos|about( me)?|objecti(?:f|ve)|"
                            r"pr[ée]sentation|accroche)\s*:?\s*$")


@dataclass
class Advice:
    id: str
    level: str  # ok, info, warn, fail
    code: str
    title: str
    detail: str = ""
    samples: list[str] = field(default_factory=list)
    params: dict = field(default_factory=dict)


def _lines(text: str) -> list[str]:
    return [line.rstrip() for line in text.splitlines() if line.strip()]


def bullet_lines(text: str) -> list[str]:
    """Lines that read like achievements: bullets, or long sentences without a date."""
    bullets = [m.group("body").strip() for line in _lines(text) if (m := BULLET.match(line))]
    if len(bullets) >= 3:
        return bullets
    return [line.strip() for line in _lines(text) if 40 <= len(line.strip()) <= 300 and not DATE_LIKE.search(line)]


def image_count(path: str) -> int:
    """Images bigger than an icon (a photo, a logo): pdfimages -list."""
    try:
        out = subprocess.run(["pdfimages", "-list", path], capture_output=True, text=True, timeout=15, check=True).stdout
    except (subprocess.SubprocessError, OSError):
        return 0
    count = 0
    for line in out.splitlines()[2:]:
        parts = line.split()
        if len(parts) > 4 and parts[3].isdigit() and parts[4].isdigit() and int(parts[3]) >= 80 and int(parts[4]) >= 80:
            count += 1
    return count


def check(text: str, pages: int, ats: dict, profile: dict | None, images: int) -> list[Advice]:
    out: list[Advice] = []
    years = round(ats.get("experience_months", 0) / 12)
    words = len(text.split())

    # Length: one page early in a career, two at most.
    if pages > 2:
        out.append(Advice("advice_length", "warn", "length.too_long", f"{pages} pages",
                          "Recruiters skim: two pages at most, one early in a career.", params={"pages": pages}))
    elif pages == 2 and 0 < years < 5:
        out.append(Advice("advice_length", "info", "length.two_pages_junior", f"2 pages for about {years} years of experience",
                          "One page is the usual length below about ten years of experience.", params={"years": years}))
    else:
        out.append(Advice("advice_length", "ok", "length.ok", f"{pages} page(s)", params={"pages": pages}))

    # Density.
    per_page = words / max(pages, 1)
    if per_page < 150:
        out.append(Advice("advice_density", "info", "density.sparse", f"About {int(per_page)} words per page",
                          params={"words": int(per_page)}))
    elif per_page > 850:
        out.append(Advice("advice_density", "warn", "density.dense", f"About {int(per_page)} words per page",
                          "A dense page is skimmed, not read: keep the strongest points.", params={"words": int(per_page)}))

    bullets = bullet_lines(text)
    # Results with numbers.
    results = [b for b in bullets if RESULT.search(b)]
    if not bullets:
        pass
    elif not results:
        out.append(Advice("advice_results", "warn", "results.none", "No quantified result",
                          "Describe results, not only tasks: how much, how many, how fast.",
                          [b[:160] for b in bullets[:3]], {"lines": len(bullets)}))
    elif len(results) < 3:
        out.append(Advice("advice_results", "info", "results.few", f"{len(results)} quantified result(s)",
                          samples=[r[:160] for r in results[:3]], params={"count": len(results)}))
    else:
        out.append(Advice("advice_results", "ok", "results.ok", f"{len(results)} quantified results",
                          samples=[r[:160] for r in results[:3]], params={"count": len(results)}))

    # Action verbs at the start of the achievement lines.
    if len(bullets) >= 4:
        starts = [b for b in bullets if VERB.match(re.sub(r"^[^\wÀ-ÿ]+", "", b))]
        ratio = round(100 * len(starts) / len(bullets))
        others = [b[:120] for b in bullets if b not in starts][:4]
        if ratio < 40:
            out.append(Advice("advice_verbs", "warn", "verbs.few", f"{ratio}% of the lines start with an action verb",
                              samples=others, params={"ratio": ratio, "lines": len(bullets)}))
        else:
            out.append(Advice("advice_verbs", "ok", "verbs.ok", f"{ratio}% of the lines start with an action verb",
                              params={"ratio": ratio}))
        long = [b for b in bullets if len(b) > 220]
        if long:
            out.append(Advice("advice_long_lines", "info", "bullets.long", f"{len(long)} line(s) over 220 characters",
                              samples=[b[:160] + "…" for b in long[:3]], params={"count": len(long)}))
    elif bullets:
        out.append(Advice("advice_bullets", "info", "bullets.few", "Few bullet points", params={"lines": len(bullets)}))

    # First person.
    pronouns = len(PRONOUN.findall(text))
    if pronouns > 6:
        out.append(Advice("advice_pronouns", "info", "pronouns.many", f"{pronouns} first-person words",
                          params={"count": pronouns}))

    # A title under the name, a short summary.
    headline = (profile or {}).get("fields", {}).get("headline", "")
    if not headline:
        out.append(Advice("advice_headline", "warn", "headline.missing", "No job title under the name"))
    else:
        out.append(Advice("advice_headline", "ok", "headline.ok", f"Title: {headline[:80]}", params={"title": headline[:80]}))
    if not any(SUMMARY_TITLES.match(line) for line in _lines(text)[:40]):
        out.append(Advice("advice_summary", "info", "summary.missing", "No profile summary"))

    # Links.
    if ats["links"]["linkedin"]:
        out.append(Advice("advice_links", "ok", "links.linkedin", "LinkedIn profile", params={"url": ats["links"]["linkedin"][0]}))
    else:
        out.append(Advice("advice_links", "info", "links.no_linkedin", "No LinkedIn profile"))

    # Languages without a level.
    no_level = [l["name"] for l in ats["languages"] if not l["level"]]
    if no_level:
        out.append(Advice("advice_languages", "info", "languages.no_level", "Language(s) without a level: " + ", ".join(no_level),
                          params={"languages": ", ".join(no_level)}))

    # Reverse chronological order: the first dated entries should be the most recent.
    starts = [r["start"] for r in ats["date_ranges"]]
    if len(starts) >= 3:
        ascending = sum(1 for a, b in zip(starts, starts[1:]) if b > a)
        if ascending > len(starts) // 2:
            out.append(Advice("advice_order", "warn", "order.chronological", "Oldest positions first",
                              samples=[r["raw"] for r in ats["date_ranges"][:4]]))

    # Personal data.
    personal = ats.get("personal_data", [])
    if "ssn" in personal:
        out.append(Advice("advice_personal", "fail", "personal.ssn", "A social security number appears in the CV"))
    others = [p for p in personal if p != "ssn"]
    if others:
        out.append(Advice("advice_personal", "warn", "personal.data", "Personal data: " + ", ".join(others),
                          params={"items": ",".join(others)}))
    if images:
        out.append(Advice("advice_photo", "info", "photo.present", f"{images} image(s) in the PDF", params={"count": images}))

    # Clichés.
    cliches = list(dict.fromkeys(m.group(0).lower() for m in CLICHES.finditer(text)))
    if len(cliches) >= 2:
        out.append(Advice("advice_cliches", "info", "cliches.found", "Generic adjectives: " + ", ".join(cliches[:6]),
                          samples=cliches[:6], params={"words": ", ".join(cliches[:6])}))
    return out
