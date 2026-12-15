// Generates the favicons and the Open Graph images in public/.
// Run in a throwaway container (the tools are not project dependencies):
//   docker run --rm -v "$PWD":/app -w /tmp/gen node:24-slim sh -c \
//     'npm i --silent @resvg/resvg-js@2.6.2 @expo-google-fonts/inter-tight@0.4.2 png-to-ico@3.0.2 && cp /app/scripts/icons.mjs . && node icons.mjs'
import { Resvg } from "@resvg/resvg-js";
import pngToIco from "png-to-ico";
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

const require = createRequire(join(process.cwd(), "x.js"));
const fontDir = dirname(require.resolve("@expo-google-fonts/inter-tight/package.json"));
const fonts = ["400Regular", "600SemiBold", "800ExtraBold"].map((w) => join(fontDir, w, `InterTight_${w}.ttf`));
const out = "/app/public";

const sign = `<path fill="#2145ff" d="M2 3h16v6H8v30h10v6H2zM30 3h16v42H30v-6h10V9H30zM13 11h14v4H13zM21 33h14v4H21z"/><path fill="#d5ff2f" d="M14 20h20v8H14z"/>`;

const render = (svg, width) =>
  new Resvg(svg, { fitTo: { mode: "width", value: width }, font: { fontFiles: fonts, loadSystemFonts: false, defaultFontFamily: "Inter Tight" } }).render().asPng();

// Favicon: the sign alone, on a transparent background.
const favicon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48">${sign}</svg>`;
writeFileSync(`${out}/favicon.svg`, favicon + "\n");
// App icons: the sign on white, with a safe margin (maskable).
const tile = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#ffffff"/><g transform="translate(8 8)">${sign}</g></svg>`;
for (const [name, size] of [["apple-touch-icon.png", 180], ["icon-192.png", 192], ["icon-512.png", 512]]) writeFileSync(`${out}/${name}`, render(tile, size));
writeFileSync(`${out}/favicon.ico`, await pngToIco([render(favicon, 32), render(favicon, 16)]));

// Open Graph images, one per language.
const og = {
  fr: { eyebrow: "ANALYSE DE LISIBILITÉ · PDF", l1: "Votre CV est-il", l2a: "vraiment", l2b: "lisible ?", sub: "Ce qu’un logiciel de recrutement lit vraiment dans votre CV." },
  en: { eyebrow: "PDF READABILITY ANALYSIS", l1: "Is your CV really", l2a: "", l2b: "readable?", sub: "What recruitment software actually reads in your CV." },
};
for (const [lang, t] of Object.entries(og)) {
  const word = t.l2a ? `<tspan>${t.l2a} </tspan>` : "";
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630">
  <rect width="1200" height="630" fill="#f7f9fc"/>
  <g transform="translate(80 70) scale(1.25)">${sign}</g>
  <text x="152" y="113" font-family="Inter Tight" font-weight="800" font-size="40" letter-spacing="-1.8" fill="#152035">AuditMyCV</text>
  <text x="80" y="230" font-family="Inter Tight" font-weight="800" font-size="20" letter-spacing="1.6" fill="#2145ff">${t.eyebrow}</text>
  <text x="80" y="330" font-family="Inter Tight" font-weight="800" font-size="92" letter-spacing="-4" fill="#152035">${t.l1}</text>
  <rect x="${t.l2a ? 452 : 72}" y="362" width="${lang === "fr" ? 292 : 400}" height="104" rx="6" fill="#d5ff2f"/>
  <text x="80" y="440" font-family="Inter Tight" font-weight="800" font-size="92" letter-spacing="-4" fill="#152035">${word}<tspan>${t.l2b}</tspan></text>
  <text x="80" y="540" font-family="Inter Tight" font-weight="400" font-size="32" fill="#526071">${t.sub}</text>
  <rect x="1040" y="70" width="80" height="490" fill="#2145ff"/>
</svg>`;
  writeFileSync(`${out}/og-${lang}.png`, render(svg, 1200));
}
console.log("ok");
