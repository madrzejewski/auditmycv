// Structured data (schema.org, JSON-LD) for search engines and answer engines.
// One graph per page: the organisation and the site are referenced by @id so
// that every page describes the same entities.
import type { BreadcrumbList, FAQPage, Organization, Graph, Person, Thing, WebApplication, WebPage, WebSite } from "schema-dts";
import { htmlLang, path, siteDict, type Lang, type RouteKey } from "../i18n";
import { author, repoUrl } from "./site";

export function ids(site: URL) {
  return {
    org: new URL("/#organization", site).href,
    website: new URL("/#website", site).href,
    app: new URL("/#webapp", site).href,
    author: `${author.url}/#person`,
  };
}

/** The author of the site (references: his site and the article behind the project). */
export function person(site: URL): Person {
  return {
    "@type": "Person",
    "@id": ids(site).author,
    name: author.name,
    url: author.url,
    sameAs: [author.url, author.article.fr, author.article.en, ...(repoUrl ? [repoUrl] : [])],
  };
}

export function organization(site: URL): Organization {
  return {
    "@type": "Organization",
    "@id": ids(site).org,
    name: "AuditMyCV",
    url: site.href,
    logo: { "@type": "ImageObject", url: new URL("/icon-512.png", site).href, width: "512", height: "512" },
    founder: { "@id": ids(site).author },
    ...(repoUrl ? { sameAs: [repoUrl] } : {}),
  };
}

export function website(site: URL, lang: Lang): WebSite {
  return {
    "@type": "WebSite",
    "@id": ids(site).website,
    name: "AuditMyCV",
    url: site.href,
    inLanguage: ["fr-FR", "en-GB"],
    publisher: { "@id": ids(site).org },
    description: siteDict(lang).home.description,
  };
}

/** The product itself: a free web application with paid offers. */
export function webApplication(site: URL, lang: Lang): WebApplication {
  const d = siteDict(lang);
  return {
    "@type": "WebApplication",
    "@id": ids(site).app,
    name: "AuditMyCV",
    url: new URL(path("analyze", lang), site).href,
    applicationCategory: "BusinessApplication",
    operatingSystem: "Web",
    browserRequirements: "HTML5",
    inLanguage: htmlLang[lang],
    description: d.home.description,
    publisher: { "@id": ids(site).org },
    featureList: d.home.checks.map((c) => c.title).concat(d.signIn.benefits),
    ...(repoUrl ? { softwareHelp: { "@type": "CreativeWork", url: repoUrl } } : {}),
    isAccessibleForFree: true,
    author: { "@id": ids(site).author },
    offers: { "@type": "Offer", price: "0", priceCurrency: "EUR", availability: "https://schema.org/InStock" },
  };
}

export function faqPage(items: { q: string; a: string }[]): FAQPage {
  return {
    "@type": "FAQPage",
    mainEntity: items.map((i) => ({ "@type": "Question", name: i.q, acceptedAnswer: { "@type": "Answer", text: i.a } })),
  };
}

export function breadcrumbs(site: URL, lang: Lang, trail: { key: RouteKey; name: string }[]): BreadcrumbList {
  const home = { key: "home" as RouteKey, name: siteDict(lang).nav.home };
  return {
    "@type": "BreadcrumbList",
    itemListElement: [home, ...trail].map((t, i) => ({
      "@type": "ListItem",
      position: i + 1,
      name: t.name,
      item: new URL(path(t.key, lang), site).href,
    })),
  };
}

export function webPage(site: URL, url: URL, lang: Lang, title: string, description: string, type: "WebPage" | "AboutPage" | "FAQPage" = "WebPage"): WebPage {
  return {
    "@type": type,
    "@id": url.href + "#webpage",
    url: url.href,
    name: title,
    description,
    inLanguage: htmlLang[lang],
    isPartOf: { "@id": ids(site).website },
    about: { "@id": ids(site).app },
  } as WebPage;
}

export function graph(...nodes: Thing[]): Graph {
  return { "@context": "https://schema.org", "@graph": nodes as Graph["@graph"] };
}
