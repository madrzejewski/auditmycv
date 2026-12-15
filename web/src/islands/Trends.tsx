// Public, anonymous statistics: the most frequent keywords in CVs or job ads,
// by job family and kind. A real table (caption, headers) with bars drawn in
// CSS; the numbers are always written out.
import { useId, useState } from "react";
import { api, type Stats } from "../lib/api";
import { families, familyLabel, kinds } from "../i18n/families";
import type { Lang } from "../i18n/routes";
import { useLoad, useT } from "./hooks";
import { Gate } from "./Gate";

export default function Trends({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const tr = t.trends;
  const [source, setSource] = useState<"cv" | "job">("cv");
  const [family, setFamily] = useState("");
  const [kind, setKind] = useState("");
  const [load, reload] = useLoad(() => api.stats(source, family, kind, 30), [source, family, kind]);
  const famId = useId();
  const kindId = useId();
  const pct = new Intl.NumberFormat(lang === "fr" ? "fr-FR" : "en-GB", { style: "percent", maximumFractionDigits: 0 });

  return (
    <div className="flex flex-col gap-6">
      <div className="card flex flex-col gap-4 p-5 md:flex-row md:items-end md:gap-6">
        <fieldset className="flex flex-col gap-2">
          <legend className="text-label text-ink">{tr.source}</legend>
          <div className="mt-2 inline-flex rounded-lg border border-border bg-white p-1">
            {(["cv", "job"] as const).map((s) => (
              <label key={s} className={`cursor-pointer rounded-md px-4 py-2 text-label has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-focus ${source === s ? "bg-brand text-white" : "text-ink"}`}>
                <input type="radio" name="source" value={s} checked={source === s} onChange={() => setSource(s)} className="sr-only" />
                {s === "cv" ? tr.cv : tr.job}
              </label>
            ))}
          </div>
        </fieldset>
        <div className="flex flex-col gap-2">
          <label htmlFor={famId} className="text-label text-ink">
            {tr.family}
          </label>
          <select id={famId} className="field min-w-64" value={family} onChange={(e) => setFamily(e.target.value)}>
            <option value="">{tr.all}</option>
            {Object.keys(families[lang]).map((f) => (
              <option key={f} value={f}>
                {familyLabel(lang, f)}
              </option>
            ))}
          </select>
        </div>
        <div className="flex flex-col gap-2">
          <label htmlFor={kindId} className="text-label text-ink">
            {tr.kind}
          </label>
          <select id={kindId} className="field min-w-48" value={kind} onChange={(e) => setKind(e.target.value)}>
            <option value="">{tr.allKinds}</option>
            {Object.entries(kinds[lang]).map(([k, label]) => (
              <option key={k} value={k}>
                {label}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Height reserved while loading: no layout shift when the data arrives. */}
      <div className="min-h-[60rem] lg:min-h-[52rem]">
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(s: Stats) => (
          <div className="grid items-start gap-6 lg:grid-cols-[2fr_1fr]">
            <div className="card overflow-x-auto p-5">
              {s.keywords.length === 0 ? (
                <p className="text-body text-muted">{tr.empty}</p>
              ) : (
                <table className="w-full border-collapse text-left">
                  <caption className="pb-3 text-left text-label text-ink">
                    {tr.caption(s.source, family ? familyLabel(lang, family) : tr.all)} · {tr.docs(s.docs, s.source)}
                  </caption>
                  <thead>
                    <tr className="border-b border-line text-small text-muted">
                      <th scope="col" className="py-2 pr-4 font-semibold">
                        {tr.keyword}
                      </th>
                      <th scope="col" className="py-2 pr-4 font-semibold">
                        {tr.kind}
                      </th>
                      <th scope="col" className="w-1/2 py-2 font-semibold">
                        {tr.share}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {s.keywords.map((k) => {
                      const share = s.docs ? k.docs / s.docs : 0;
                      return (
                        <tr key={k.id} className="border-b border-line last:border-0">
                          <th scope="row" className="py-2 pr-4 text-body font-semibold text-ink">
                            {k.name}
                          </th>
                          <td className="py-2 pr-4 text-small text-muted">{kinds[lang][k.kind] ?? k.kind}</td>
                          <td className="py-2">
                            <div className="flex items-center gap-3">
                              {/* SVG, not a style attribute: the CSP allows no inline style. */}
                              <svg aria-hidden="true" className="h-2.5 flex-1" viewBox="0 0 100 10" preserveAspectRatio="none">
                                <rect width="100" height="10" rx="1" className="fill-info-bg" />
                                <rect width={Math.max(2, share * 100)} height="10" rx="1" className="fill-brand" />
                              </svg>
                              <span className="w-28 shrink-0 text-right text-small text-ink">
                                {pct.format(share)} · {k.docs}
                              </span>
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </div>
            <div className="card p-5">
              <h2 className="text-label text-ink">{tr.families}</h2>
              <p className="mt-1 text-small text-muted">{tr.docs(s.total, s.source)}</p>
              <ul className="mt-3 flex flex-col gap-2">
                {s.families.map((f) => (
                  <li key={f.family}>
                    <button type="button" className="link text-small" onClick={() => setFamily(f.family)}>
                      {familyLabel(lang, f.family)}
                    </button>
                    <span className="text-small text-muted"> · {f.docs}</span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        )}
      </Gate>
      </div>
    </div>
  );
}
