// Normalised keywords of the CV, how common each one is among the CVs of the
// same job family (anonymous statistics), and the detected family, which the
// owner can correct.
import { useId, useState } from "react";
import type { AppDict } from "../../i18n/app";
import { familyLabel, kinds } from "../../i18n/families";
import type { Lang } from "../../i18n/routes";
import { api, type Scan, type SkillView } from "../../lib/api";
import { useAction } from "../hooks";
import { Live, Message } from "../ui";

export function Skills({ scan, t, lang, onChange }: { scan: Scan; t: AppDict; lang: Lang; onChange: () => void }) {
  const s = t.skills;
  const fam = scan.family;
  const selectId = useId();
  const [saved, setSaved] = useState(false);
  const { pending, error, run } = useAction(t);
  if (!fam) return null;
  const current = fam.chosen || fam.detected;
  const pct = new Intl.NumberFormat(lang === "fr" ? "fr-FR" : "en-GB", { style: "percent", maximumFractionDigits: 0 });
  const groups = new Map<string, SkillView[]>();
  for (const k of scan.skills ?? []) groups.set(k.kind, [...(groups.get(k.kind) ?? []), k]);

  return (
    <section className="flex flex-col gap-4 py-5.5" aria-labelledby="skills-title">
      <div>
        <h2 id="skills-title" className="text-h3 text-ink md:text-h2">
          {s.title}
        </h2>
        <p className="mt-1 max-w-[52rem] text-body text-muted">{s.lead}</p>
      </div>

      <div className="card flex flex-col gap-3 p-5 md:flex-row md:items-end md:gap-8">
        <div className="flex flex-1 flex-col gap-1">
          <p className="text-micro text-muted uppercase">{s.family}</p>
          <p className="text-proof text-ink">{familyLabel(lang, current)}</p>
          {fam.scores && fam.scores.length > 1 && (
            <p className="text-small text-muted">{fam.scores.map((x) => `${familyLabel(lang, x.family)} ${x.score} %`).join(" · ")}</p>
          )}
          <p className="text-small text-muted">{s.familyHelp}</p>
        </div>
        {scan.owner && (
        <div className="flex flex-col gap-2">
          <label htmlFor={selectId} className="text-label text-ink">
            {s.change}
          </label>
          <select
            id={selectId}
            className="field min-w-64 pr-8"
            value={current}
            disabled={pending}
            onChange={async (e) => {
              setSaved(false);
              if ((await run(() => api.setFamily(scan.id, e.target.value).then(() => true))) === true) {
                setSaved(true);
                onChange();
              }
            }}
          >
            {fam.options.map((o) => (
              <option key={o} value={o}>
                {familyLabel(lang, o)}
              </option>
            ))}
          </select>
        </div>
        )}
      </div>
      {saved && <Live>{s.saved}</Live>}
      {error && <Message tone="error" title={error} role="alert" />}

      {groups.size === 0 ? (
        <p className="text-body text-muted">{s.none}</p>
      ) : (
        <div className="card flex flex-col gap-4 p-5">
          <p className="text-small text-muted">{fam.docs > 1 ? s.shareHelp(familyLabel(lang, current), fam.docs) : s.firstOne}</p>
          <dl className="grid gap-x-8 gap-y-4 md:grid-cols-2">
            {[...groups.entries()].map(([kind, items]) => (
              <div key={kind} className="flex flex-col gap-2">
                <dt className="text-label text-ink">{kinds[lang][kind] ?? kind}</dt>
                <dd>
                  <ul className="flex flex-wrap gap-2">
                    {items.map((k) => (
                      <li key={k.id} className="inline-flex items-baseline gap-1.5 rounded-md border border-line bg-white px-3 py-1.5 text-small text-ink">
                        {k.name}
                        {k.count > 1 && <span className="text-muted">×{k.count}</span>}
                        {fam.docs > 1 && (
                          <span className="text-muted">
                            · {pct.format(k.family_docs / fam.docs)}
                            <span className="sr-only"> {s.inFamily(k.family_docs, fam.docs)}</span>
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </section>
  );
}
