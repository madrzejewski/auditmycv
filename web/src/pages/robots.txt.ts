// robots.txt: every crawler is welcome, search engines and AI answer engines
// alike (named explicitly so that a later "Disallow" for one of them is a
// deliberate choice). Personal pages and the API are excluded.
import type { APIRoute } from "astro";
import { locales, routes } from "../i18n/routes";

const privatePaths = (["signInLink", "reports", "report", "projects", "project", "account", "admin"] as const).flatMap((k) =>
  locales.map((l) => routes[k][l]),
);

const aiCrawlers = ["GPTBot", "OAI-SearchBot", "ChatGPT-User", "ClaudeBot", "Claude-SearchBot", "Claude-User", "PerplexityBot", "Perplexity-User", "Google-Extended", "Applebot-Extended", "CCBot", "Meta-ExternalAgent", "MistralAI-User"];

export const GET: APIRoute = ({ site }) => {
  const rules = ["Allow: /", "Disallow: /api/", "Disallow: /runner/", ...privatePaths.map((p) => `Disallow: ${p}`)].join("\n");
  const body = [
    ...aiCrawlers.map((ua) => `User-agent: ${ua}`),
    "User-agent: *",
    rules,
    "",
    `Sitemap: ${new URL("/sitemap-index.xml", site).href}`,
    `Sitemap: ${new URL("/sitemap-shares.xml", site).href}`,
    "",
  ].join("\n");
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
};
