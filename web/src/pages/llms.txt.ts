// llms.txt (https://llmstxt.org): a plain summary of the site for language
// models and answer engines, generated from the same texts as the pages.
import type { APIRoute } from "astro";
import { siteDict, path } from "../i18n";
import { audit } from "../i18n/audit";

export const GET: APIRoute = ({ site }) => {
  const fr = siteDict("fr");
  const en = siteDict("en");
  const u = (p: string) => new URL(p, site).href;
  const faq = (items: { q: string; a: string }[]) => items.map((i) => `- ${i.q} ${i.a}`).join("\n");
  const body = `# AuditMyCV

> ${en.home.description}

AuditMyCV checks how applicant tracking systems (ATS) read a PDF CV. It extracts the text with several independent extractors (pdftotext, pdfminer.six, pypdf, Apache Tika) and a CV parser, then reports findings with the passage concerned and a suggested fix: missing text, reading order, detached dates, columns, unreadable icons or fonts, contact details. The service is free and open source: the full report needs no account (up to 10 analyses a day), a free account adds AI analysis, comparison with a job ad and projects. It was built by Alexis Madrzejewski (${"https://madrzejewski.com"}) after his article on LaTeX CVs and ATS.

## Pages (English)

- [Home](${u(path("home", "en"))}): ${en.home.lead}
- [Method](${u(path("method", "en"))}): ${en.method.lead}
- [Sample report](${u(path("sample", "en"))}): ${audit.en.description}
- [Trends](${u(path("trends", "en"))}): ${en.trends.description} Raw data: ${u("/api/stats")} (JSON).
- [About](${u(path("about", "en"))}): ${en.about.description}
- [Privacy](${u(path("privacy", "en"))}): ${en.privacy.description}
- [Analyze a CV](${u(path("analyze", "en"))}): ${en.analyze.description}

## Pages (français)

- [Accueil](${u(path("home", "fr"))}) : ${fr.home.lead}
- [Méthode](${u(path("method", "fr"))}) : ${fr.method.lead}
- [Exemple de rapport](${u(path("sample", "fr"))}) : ${audit.fr.description}
- [Tendances](${u(path("trends", "fr"))}) : ${fr.trends.description}
- [À propos](${u(path("about", "fr"))}) : ${fr.about.description}
- [Confidentialité](${u(path("privacy", "fr"))}) : ${fr.privacy.description}

## FAQ

${faq(en.home.faq)}

## Limits

${en.limit}
`;
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
};
