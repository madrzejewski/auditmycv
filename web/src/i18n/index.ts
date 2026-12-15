import { fr } from "./site.fr";
import { en } from "./site.en";
import type { Lang } from "./routes";

export * from "./routes";
export type { SiteDict } from "./site.fr";

const dicts = { fr, en };

export function siteDict(lang: Lang) {
  return dicts[lang];
}

export const htmlLang: Record<Lang, string> = { fr: "fr-FR", en: "en-GB" };
