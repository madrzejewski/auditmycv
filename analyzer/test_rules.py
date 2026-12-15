"""Unit tests of the pure-Python rules (no PDF tools needed): python3 test_rules.py"""
from datetime import date

import advice
import atsregex

TEXT = """Camille Martin
Ingénieure DevOps
75011 Paris · 06 12 34 56 78 · +44 20 7946 0958 · camille@exemple.fr
linkedin.com/in/camille · github.com/camille
Expérience
Mars 2021 – aujourd'hui  Ingénieure, Acme
- Réduit de 40 % le temps de déploiement
- Migré 120 serveurs vers Kubernetes
- Piloté une équipe de 5 personnes
01/2017 - 02/2021 Administratrice système
- Automatisé les sauvegardes
Formation
Master informatique, 2016 · Bac+5
Langues : Anglais C1, Espagnol notions, Allemand
Permis B · Née le 3 mai 1990 · Mariée, 2 enfants
"""


def test_extract():
    a = atsregex.extract(TEXT, today=date(2026, 12, 1))
    assert a["emails"] == ["camille@exemple.fr"]
    assert "06 12 34 56 78" in a["phones"] and any(p.startswith("+44") for p in a["phones"])
    assert a["links"]["linkedin"] and a["links"]["github"]
    assert a["locations"] == ["75011 Paris"]
    assert a["date_ranges"][0] == {"raw": "Mars 2021 – aujourd'hui", "start": "2021-03", "end": "2026-12", "current": True}
    assert a["date_ranges"][1]["start"] == "2017-01" and a["date_ranges"][1]["end"] == "2021-02"
    assert 115 <= a["experience_months"] <= 120
    assert a["highest_degree"] == "Master"
    levels = {l["name"]: l["level"] for l in a["languages"]}
    assert levels["anglais"] == "C1" and levels["espagnol"].lower() == "notions" and levels["allemand"] == ""
    assert a["driving_licence"] is True
    assert set(a["personal_data"]) >= {"birth", "family"}


def test_advice():
    a = atsregex.extract(TEXT, today=date(2026, 12, 1))
    tips = {t.code: t for t in advice.check(TEXT, 1, a, {"fields": {"headline": "Ingénieure DevOps"}}, images=1)}
    assert "results.ok" in tips and tips["results.ok"].params["count"] == 3
    assert "verbs.ok" in tips
    assert "personal.data" in tips and "photo.present" in tips
    assert "languages.no_level" in tips and "allemand" in tips["languages.no_level"].params["languages"]
    assert "headline.ok" in tips and "links.linkedin" in tips


def test_order():
    text = "2010 - 2012 A\n2013 - 2015 B\n2016 - 2020 C\n"
    a = atsregex.extract(text, today=date(2026, 1, 1))
    assert "order.chronological" in {t.code for t in advice.check(text, 1, a, None, 0)}


if __name__ == "__main__":
    for name, fn in list(globals().items()):
        if name.startswith("test_"):
            fn()
            print("ok", name)
