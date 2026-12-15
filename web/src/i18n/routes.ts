// Every page of the site, with its path in each language. Pages link to each
// other through these keys, never through hard-coded paths, so a slug can be
// renamed in one place.

export const locales = ["fr", "en"] as const;
export type Lang = (typeof locales)[number];
export const defaultLang: Lang = "fr";

export const routes = {
  home: { fr: "/", en: "/en" },
  method: { fr: "/methode", en: "/en/method" },
  sample: { fr: "/exemple-de-rapport", en: "/en/sample-report" },
  privacy: { fr: "/confidentialite", en: "/en/privacy" },
  trends: { fr: "/tendances", en: "/en/trends" },
  status: { fr: "/statut", en: "/en/status" },
  about: { fr: "/a-propos", en: "/en/about" },
  terms: { fr: "/conditions", en: "/en/terms" },
  analyze: { fr: "/analyser", en: "/en/analyze" },
  // Pages that need a session or show personal data: never indexed.
  signIn: { fr: "/connexion", en: "/en/sign-in" },
  signInLink: { fr: "/connexion/lien", en: "/en/sign-in/link" },
  reports: { fr: "/mes-rapports", en: "/en/my-reports" },
  report: { fr: "/rapport", en: "/en/report" },
  projects: { fr: "/projets", en: "/en/projects" },
  project: { fr: "/projet", en: "/en/project" },
  account: { fr: "/compte", en: "/en/account" },
  admin: { fr: "/admin", en: "/en/admin" },
} as const satisfies Record<string, Record<Lang, string>>;

export type RouteKey = keyof typeof routes;

const privateRoutes: RouteKey[] = ["signInLink", "reports", "report", "projects", "project", "account", "admin"];

export function path(key: RouteKey, lang: Lang): string {
  return routes[key][lang];
}

export function routeOf(pathname: string): RouteKey | undefined {
  const clean = pathname.replace(/\.html$/, "").replace(/(.)\/$/, "$1") || "/";
  return (Object.keys(routes) as RouteKey[]).find((k) => locales.some((l) => routes[k][l] === clean));
}

/** hreflang alternates of a page, x-default pointing to French. */
export function alternatesFor(pathname: string): { lang: string; path: string }[] {
  const key = routeOf(pathname);
  if (!key) return [];
  return [...locales.map((l) => ({ lang: l, path: routes[key][l] })), { lang: "x-default", path: routes[key].fr }];
}

export function isPrivatePath(pathname: string): boolean {
  const key = routeOf(pathname);
  return key !== undefined && privateRoutes.includes(key);
}
