// AuditMyCV website: static pages (Astro) + React islands for the parts that
// talk to the API. Everything is prerendered: no Node server in production,
// Caddy serves dist/ and proxies /api to the Go backend.
import { defineConfig } from "astro/config";
import react from "@astrojs/react";
import sitemap from "@astrojs/sitemap";
import tailwindcss from "@tailwindcss/vite";
import { alternatesFor, isPrivatePath } from "./src/i18n/routes.ts";

const site = process.env.SITE_URL ?? "http://localhost:8083";
const api = process.env.API_URL ?? "http://localhost:8080";
// The project folder may be a network or VM mount without inotify.
const polling = process.env.WATCH_POLLING === "true";

export default defineConfig({
  site,
  trailingSlash: "never",
  build: { format: "file", inlineStylesheets: "always" },
  i18n: { defaultLocale: "fr", locales: ["fr", "en"], routing: { prefixDefaultLocale: false } },
  prefetch: { prefetchAll: false, defaultStrategy: "hover" },
  // Content-Security-Policy <meta> with a hash of every inline script and
  // style Astro emits; frame-ancestors and the other headers are set by Caddy.
  security: {
    csp: {
      directives: ["default-src 'self'", "img-src 'self' data:", "font-src 'self'", "connect-src 'self'", "form-action 'self'", "base-uri 'self'", "object-src 'none'"],
    },
  },
  integrations: [
    react(),
    sitemap({
      filter: (page) => !isPrivatePath(new URL(page).pathname),
      serialize(item) {
        const path = new URL(item.url).pathname;
        item.links = alternatesFor(path).map(({ lang, path: p }) => ({ lang, url: new URL(p, site).href }));
        return item;
      },
    }),
  ],
  vite: {
    plugins: [tailwindcss()],
    server: {
      watch: polling ? { usePolling: true, interval: 300 } : undefined,
      // Same origin as in production: the session cookie and CSRF checks work as is.
      proxy: Object.fromEntries(
        ["/api", "/r/", "/r-assets", "/sitemap-shares.xml", "/status", "/healthz", "/readyz"].map((p) => [p, { target: api, changeOrigin: false }]),
      ),
    },
  },
});
