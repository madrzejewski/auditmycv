// Findings of the report in two groups: readability (can an ATS read the
// text?) and writing advice (what recruiters look for). Titles and advice are
// written in the reader's language from each finding's code; the passages
// quoted as evidence are shown as extracted.
import type { AppDict } from "../../i18n/app";
import { translateFinding } from "../../i18n/findings";
import type { Lang } from "../../i18n/routes";
import type { Finding, Scan } from "../../lib/api";
import type { Tone } from "../../lib/tones";
import { Icon, Message, Status } from "../ui";

const toneOf: Record<Finding["level"], Tone> = { fail: "error", warn: "warning", info: "info", ok: "success" };
const order: Finding["level"][] = ["fail", "warn", "info", "ok"];

export function Summary({ scan, t }: { scan: Scan; t: AppDict }) {
  const c = scan.counts ?? { fail: 0, warn: 0, ok: 0, info: 0 };
  const levels = ["fail", "warn", "ok"] as const;
  return (
    <ul className="flex flex-wrap gap-2.5 py-1.5" aria-label={t.report.findingsTitle}>
      {levels
        .filter((l) => (c[l] ?? 0) > 0)
        .map((l) => (
          <li key={l}>
            <Status tone={toneOf[l]}>
              {c[l]} · {t.report.levels[l]}
            </Status>
          </li>
        ))}
    </ul>
  );
}

function text(f: Finding, lang: Lang) {
  const tr = translateFinding(lang, f.code, f.params);
  return tr ?? { title: f.title, advice: f.detail };
}

function Problem({ f, t, lang }: { f: Finding; t: AppDict; lang: Lang }) {
  const { title, advice } = text(f, lang);
  const label = f.level === "info" ? t.advice.tip : t.report.levels[f.level as "fail" | "warn" | "ok"];
  return (
    <li>
      <Message tone={toneOf[f.level]} title={`${label} · ${title}`}>
        {advice && <p>{advice}</p>}
        {f.samples && f.samples.length > 0 && (
          <details className="mt-2">
            <summary className="cursor-pointer text-small text-muted">{t.advice.evidence}</summary>
            <ul className="mt-2 flex flex-col gap-1">
              {f.samples.map((s, i) => (
                <li key={i}>
                  <code className="rounded-sm bg-white px-1.5 py-0.5 text-small break-words text-ink">{s}</code>
                </li>
              ))}
            </ul>
          </details>
        )}
      </Message>
    </li>
  );
}

function Passed({ items, t, lang }: { items: Finding[]; t: AppDict; lang: Lang }) {
  if (items.length === 0) return null;
  return (
    <div className="card p-5">
      <h4 className="text-label text-success">{t.report.levels.ok}</h4>
      <ul className="mt-3 grid gap-x-8 gap-y-2.5 md:grid-cols-2">
        {items.map((f, i) => (
          <li key={`${f.id}-${i}`} className="flex gap-2.5">
            <Icon name="check" className="text-success" />
            <span className="text-body break-words text-ink">{text(f, lang).title}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function Group({ id, title, lead, items, t, lang }: { id: string; title: string; lead: string; items: Finding[]; t: AppDict; lang: Lang }) {
  const sorted = [...items].sort((a, b) => order.indexOf(a.level) - order.indexOf(b.level));
  return (
    <section className="flex flex-col gap-3 py-5.5" aria-labelledby={id}>
      <div>
        <h3 id={id} className="text-h3 text-ink">
          {title}
        </h3>
        <p className="mt-1 text-body text-muted">{lead}</p>
      </div>
      <ul className="flex flex-col gap-3">
        {sorted
          .filter((f) => f.level !== "ok")
          .map((f, i) => (
            <Problem key={`${f.id}-${i}`} f={f} t={t} lang={lang} />
          ))}
      </ul>
      <Passed items={sorted.filter((f) => f.level === "ok")} t={t} lang={lang} />
    </section>
  );
}

export function Findings({ scan, t, lang }: { scan: Scan; t: AppDict; lang: Lang }) {
  const all = scan.findings ?? [];
  return (
    <section aria-labelledby="findings-title">
      <h2 id="findings-title" className="sr-only">
        {t.report.findingsTitle}
      </h2>
      <Group id="readability-title" title={t.advice.readability} lead={t.advice.readabilityLead} items={all.filter((f) => f.kind !== "advice")} t={t} lang={lang} />
      {all.some((f) => f.kind === "advice") && (
        <Group id="writing-title" title={t.advice.writing} lead={t.advice.writingLead} items={all.filter((f) => f.kind === "advice")} t={t} lang={lang} />
      )}
    </section>
  );
}
