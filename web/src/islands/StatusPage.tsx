// Public status page: the state of each component, figures of the last
// 24 hours, a 30-day history and the versions in service, from /status.json
// (refreshed every 30 s). Everything shown here is public on purpose: states,
// counters and versions, nothing about a CV or a person.
import { useState } from "react";
import type { Lang } from "../i18n/routes";
import type { Tone } from "../lib/tones";
import { tones } from "../lib/tones";
import { useLoad, useT } from "./hooks";
import { Icon, LinkButton, Message } from "./ui";

type State = "ok" | "degraded" | "down";

interface StatusData {
  status: State;
  checked_at: string;
  components: { name: string; status: State; detail: string; facts?: Record<string, number | string | boolean | null> }[];
  versions: { app: string; engine?: string; antivirus?: { engine: string; signatures: string; seen_at: string } };
  last_24h?: {
    analyses: number;
    service_errors: number;
    success_rate: number | null;
    median_seconds: number | null;
    p95_seconds: number | null;
    queue_wait_median_seconds: number | null;
  };
  days?: { day: string; analyses: number; service_errors: number }[];
}

// /status.json answers 503 when a component is down: still a status to show.
async function fetchStatus(): Promise<StatusData> {
  const r = await fetch("/status.json", { headers: { Accept: "application/json" }, cache: "no-store" });
  if (r.status !== 200 && r.status !== 503) throw new Error(String(r.status));
  return r.json();
}

const toneOf: Record<State, Tone> = { ok: "success", degraded: "warning", down: "error" };

export default function StatusPage({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const s = t.status;
  const [load, reload] = useLoad(fetchStatus, [], () => true, 30_000);
  const locale = lang === "fr" ? "fr-FR" : "en-GB";
  const num = new Intl.NumberFormat(locale);
  const pct = new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 1 });
  const secs = (v: number | null | undefined) =>
    v == null ? s.none : `${new Intl.NumberFormat(locale, { maximumFractionDigits: v < 10 ? 1 : 0 }).format(v)} s`;

  if (load.state === "loading") {
    return <div className="min-h-[40rem]" aria-busy="true" />;
  }
  if (load.state === "error") {
    return (
      <Message tone="error" title={s.error} role="alert">
        <LinkButton onClick={reload}>{t.common.retry}</LinkButton>
      </Message>
    );
  }
  const d = load.data;
  const tone = tones[toneOf[d.status]];
  const checked = new Date(d.checked_at).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", second: "2-digit" });

  const factText = (c: StatusData["components"][number]) => {
    const f = c.facts ?? {};
    switch (c.name) {
      case "runners":
        return s.fact.runners(Number(f.online ?? 0), Number(f.total ?? 0));
      case "antivirus":
        return s.fact.antivirus(Number(f.runners ?? 0));
      case "queue":
        return s.fact.queue(Number(f.waiting ?? 0), s.ago(Number(f.oldest_seconds ?? 0)));
      case "engine":
        return f.version ? s.fact.engine(String(f.version)) : "";
      case "ai":
        return f.budget_spent ? s.fact.aiSpent : s.fact.aiOk;
    }
    return "";
  };

  return (
    <div className="flex flex-col gap-8">
      {/* Overall state */}
      <section className={`flex flex-col gap-4 rounded-2xl p-6 md:flex-row md:items-center md:gap-6 md:p-8 ${tone.bg}`} aria-live="polite">
        <span className={`flex size-14 shrink-0 items-center justify-center rounded-full bg-white ${tone.text}`}>
          <Icon name={tone.icon} size={30} />
        </span>
        <div className="flex min-w-0 flex-col gap-1.5">
          <h2 className={`text-h3 ${tone.text}`}>{s.overall[d.status]}</h2>
          <p className="text-body text-ink">{s.overallLead[d.status]}</p>
          <p className="text-small text-muted">{s.checked(checked)}</p>
        </div>
      </section>

      {/* Components */}
      <section aria-labelledby="st-components" className="flex flex-col gap-3">
        <h2 id="st-components" className="text-proof text-ink">
          {s.componentsTitle}
        </h2>
        <ul className="grid gap-3 md:grid-cols-2">
          {d.components.map((c) => {
            const ct = tones[toneOf[c.status]];
            const fact = factText(c);
            return (
              <li key={c.name} className="card flex flex-col gap-1 p-5">
                <div className="flex items-start justify-between gap-3">
                  <h3 className="min-w-0 pt-1 text-label text-ink">{s.components[c.name] ?? c.name}</h3>
                  <span className={`inline-flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-small font-semibold ${ct.bg} ${ct.text}`}>
                    <Icon name={ct.icon} size={18} />
                    {s.state[c.status]}
                  </span>
                </div>
                <p className="text-small text-muted">{s.explain[c.name] ?? ""}</p>
                {fact && <p className="text-small text-ink">{fact}</p>}
              </li>
            );
          })}
        </ul>
      </section>

      {/* Last 24 hours */}
      {d.last_24h && (
        <section aria-labelledby="st-day" className="flex flex-col gap-3">
          <h2 id="st-day" className="text-proof text-ink">
            {s.dayTitle}
          </h2>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <Tile label={s.analyses} value={num.format(d.last_24h.analyses)} />
            <Tile
              label={s.successRate}
              value={d.last_24h.success_rate == null ? s.none : pct.format(d.last_24h.success_rate)}
              help={s.successHelp}
            />
            <Tile
              label={s.median}
              value={secs(d.last_24h.median_seconds)}
              help={d.last_24h.p95_seconds != null ? s.p95(secs(d.last_24h.p95_seconds)) : undefined}
            />
            <Tile label={s.wait} value={secs(d.last_24h.queue_wait_median_seconds)} help={s.waitHelp} />
          </dl>
        </section>
      )}

      {/* 30-day history */}
      {d.days && d.days.length > 0 && <History days={d.days} lang={lang} />}

      {/* Versions */}
      <section aria-labelledby="st-versions" className="card flex flex-col gap-4 p-5">
        <h2 id="st-versions" className="text-proof text-ink">
          {s.versionsTitle}
        </h2>
        <dl className="grid gap-4 sm:grid-cols-3">
          <div className="flex flex-col gap-1">
            <dt className="text-small text-muted">{s.app}</dt>
            <dd className="text-label text-ink">{d.versions.app}</dd>
          </div>
          {d.versions.engine && (
            <div className="flex flex-col gap-1">
              <dt className="text-small text-muted">{s.engineV}</dt>
              <dd className="text-label text-ink">{d.versions.engine}</dd>
            </div>
          )}
          {d.versions.antivirus && (
            <div className="flex flex-col gap-1">
              <dt className="text-small text-muted">{s.antivirusV}</dt>
              <dd className="text-label text-ink">
                {d.versions.antivirus.engine}
                <span className="block text-small font-normal text-muted">{s.signatures(d.versions.antivirus.signatures)}</span>
              </dd>
            </div>
          )}
        </dl>
      </section>

      {/* For monitors */}
      <section aria-labelledby="st-monitor" className="flex flex-col gap-3">
        <h2 id="st-monitor" className="text-proof text-ink">
          {s.monitorTitle}
        </h2>
        <p className="max-w-[52rem] text-body text-muted">{s.monitorLead}</p>
        <ul className="flex flex-col gap-2">
          {s.monitorItems.map(([p, what]) => (
            <MonitorUrl key={p} path={p} what={what} copy={s.copy} copied={s.copied} />
          ))}
        </ul>
      </section>
    </div>
  );
}

function Tile({ label, value, help }: { label: string; value: string; help?: string | undefined }) {
  return (
    <div className="card flex flex-col gap-1 p-5">
      <dt className="text-small text-muted">{label}</dt>
      <dd className="text-h3 text-ink">{value}</dd>
      {help && <dd className="text-small text-muted">{help}</dd>}
    </div>
  );
}

// One bar per day: height = analyses (relative to the busiest day), colour =
// share of service errors. Bars are SVG: the CSP allows no inline style.
function History({ days, lang }: { days: NonNullable<StatusData["days"]>; lang: Lang }) {
  const t = useT(lang);
  const s = t.status;
  const locale = lang === "fr" ? "fr-FR" : "en-GB";
  const fmt = (iso: string, opts: Intl.DateTimeFormatOptions) => new Date(iso + "T12:00:00").toLocaleDateString(locale, opts);
  const max = Math.max(1, ...days.map((x) => x.analyses));
  const total = days.reduce((n, x) => n + x.analyses, 0);
  const errors = days.reduce((n, x) => n + x.service_errors, 0);
  const kind = (x: (typeof days)[number]) =>
    x.analyses === 0 ? "idle" : x.service_errors === 0 ? "clean" : x.service_errors / x.analyses <= 0.05 ? "some" : "many";
  const fill = { clean: "fill-success", some: "fill-warning", many: "fill-error", idle: "fill-line" } as const;
  const swatch = { clean: "bg-success", some: "bg-warning", many: "bg-error", idle: "bg-line" } as const;
  const W = 10;
  const H = 64;

  return (
    <section aria-labelledby="st-history" className="card flex flex-col gap-4 p-5">
      <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-start">
        <div className="flex flex-col gap-1">
          <h2 id="st-history" className="text-proof text-ink">
            {s.historyTitle}
          </h2>
          <p className="text-small text-muted">{s.historyLead}</p>
        </div>
        <p className="shrink-0 text-small text-ink sm:text-right">
          {s.historyTotal(total, total ? (total - errors) / total : null, locale)}
        </p>
      </div>
      <svg viewBox={`0 0 ${days.length * W} ${H}`} className="h-24 w-full" preserveAspectRatio="none" role="img" aria-labelledby="st-history">
        {days.map((x, i) => {
          const h = x.analyses === 0 ? 4 : Math.max(8, (x.analyses / max) * H);
          return (
            <rect key={x.day} x={i * W + 1.5} y={H - h} width={W - 3} height={h} rx={1.5} className={fill[kind(x)]}>
              <title>{s.dayLabel(fmt(x.day, { day: "numeric", month: "long" }), x.analyses, x.service_errors)}</title>
            </rect>
          );
        })}
      </svg>
      <div className="flex justify-between text-small text-muted">
        <span>{fmt(days[0]!.day, { day: "numeric", month: "short" })}</span>
        <span>{fmt(days[days.length - 1]!.day, { day: "numeric", month: "short" })}</span>
      </div>
      <ul className="flex flex-wrap gap-x-5 gap-y-2 text-small text-muted">
        {(["clean", "some", "many", "idle"] as const).map((k) => (
          <li key={k} className="inline-flex items-center gap-2">
            <span aria-hidden="true" className={`size-3 rounded-sm ${swatch[k]}`} />
            {s.legend[k]}
          </li>
        ))}
      </ul>
      {/* The same figures as text, for screen readers and copy-paste. */}
      <details className="text-small">
        <summary className="link cursor-pointer">{s.dailyFigures}</summary>
        <ul className="mt-2 grid gap-1 sm:grid-cols-2 lg:grid-cols-3">
          {[...days].reverse().map((x) => (
            <li key={x.day} className="text-muted">
              {s.dayLabel(fmt(x.day, { weekday: "short", day: "numeric", month: "short" }), x.analyses, x.service_errors)}
            </li>
          ))}
        </ul>
      </details>
    </section>
  );
}

function MonitorUrl({ path, what, copy, copied }: { path: string; what: string; copy: string; copied: string }) {
  const [done, setDone] = useState(false);
  const url = (typeof location !== "undefined" ? location.origin : "") + path;
  return (
    <li className="flex flex-col gap-1 rounded-lg border border-line bg-white px-4 py-3 sm:flex-row sm:items-center sm:gap-4">
      <code className="min-w-0 break-all text-small font-semibold text-ink">{url}</code>
      <span className="flex-1 text-small text-muted">{what}</span>
      <LinkButton
        className="shrink-0 text-small"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(url);
            setDone(true);
            setTimeout(() => setDone(false), 2000);
          } catch {
            /* no clipboard: the URL is on screen */
          }
        }}
      >
        {done ? copied : copy}
      </LinkButton>
    </li>
  );
}
