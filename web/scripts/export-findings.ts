// Exports the findings' texts (src/i18n/findings.ts) as templates for the Go
// API, which renders the public shared-report pages (/r/…) on the server:
//   node scripts/export-findings.ts > ../backend/internal/report/findings.json
// Each sentence is written with "{param}" placeholders; the Go side fills
// them (report.TranslateFinding). Run it after editing findings.ts.
import { dicts, personalNames, sectionNames } from "../src/i18n/findings.ts";

const placeholders = new Proxy({} as Record<string, string>, { get: (_, k) => (typeof k === "string" ? `{${k}}` : undefined) });
const out: Record<string, unknown> = { names: { fr: { ...sectionNames.fr, ...personalNames.fr }, en: { ...sectionNames.en, ...personalNames.en } } };
for (const [lang, dict] of Object.entries(dicts)) {
  const entries: Record<string, { t: string; a: string }> = {};
  for (const [code, e] of Object.entries(dict)) {
    entries[code] = { t: e.t(placeholders), a: typeof e.a === "function" ? e.a(placeholders) : (e.a ?? "") };
  }
  out[lang] = entries;
}
process.stdout.write(JSON.stringify(out, null, 1) + "\n");
