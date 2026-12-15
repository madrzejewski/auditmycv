// A project (?id=): what each CV version fixed compared with the previous one.
import { api, ApiError, type Finding, type Timeline, type TimelineEntry } from "../lib/api";
import { translateFinding } from "../i18n/findings";
import { path, type Lang } from "../i18n/routes";
import type { AppDict } from "../i18n/app";
import { param, useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { ButtonLink, Intro, LinkButton, Message } from "./ui";

const running = (s: string) => s === "queued" || s === "running";

export default function ProjectTimeline({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const id = param("id") ?? "";
  const [load, reload] = useLoad(
    () => (id ? api.timeline(id) : Promise.reject(new ApiError(404, "not_found", ""))),
    [id],
    (tl) => tl.entries.some((e) => running(e.status)),
    3000,
  );
  return (
    <Gate load={load} t={t} lang={lang} onRetry={reload}>
      {(tl) => <ProjectView tl={tl} t={t} lang={lang} reload={reload} />}
    </Gate>
  );
}

function ProjectView({ tl, t, lang, reload }: { tl: Timeline; t: AppDict; lang: Lang; reload: () => void }) {
  const p = t.project;
  const { pending, error, run } = useAction(t);
  const entries = [...tl.entries].reverse(); // newest first
  const latest = tl.entries.at(-1);
  const fixed = tl.entries.reduce((n, e) => n + (e.diff?.resolved?.length ?? 0), 0);
  const remaining = latest?.counts ? latest.counts.fail + latest.counts.warn : 0;
  const stats: [string, string, string][] = [
    [p.fixedTotal, String(fixed), p.fixedNote],
    [p.remaining, String(remaining), p.remainingNote],
    [p.profile, latest?.completeness !== undefined ? `${latest.completeness} %` : "–", p.profileNote],
  ];

  return (
    <>
      <Intro eyebrow={p.eyebrow(tl.entries.length)} title={tl.project.name} lead={p.lead} />
      <dl className="grid gap-4 pb-6 md:grid-cols-3">
        {stats.map(([k, v, note]) => (
          <div key={k} className="card flex flex-col gap-1 px-5 py-4.5">
            <dt className="text-micro text-muted uppercase">{k}</dt>
            <dd className="text-h3 text-ink md:text-h2">{v}</dd>
            <dd className="text-small text-muted">{note}</dd>
          </div>
        ))}
      </dl>

      {tl.mixed_engines ? (
        <Message tone="warning" title={p.mixed}>
          <p>{p.mixedText}</p>
          <LinkButton className="mt-2" disabled={pending} onClick={async () => (await run(() => api.refreshProject(tl.project.id))) && reload()}>
            {p.refreshAll}
          </LinkButton>
        </Message>
      ) : (
        <Message tone="info" title={p.sameEngine}>
          {p.sameEngineText(latest?.engine_version ?? tl.current_engine)}
        </Message>
      )}
      {error && <Message tone="error" title={error} role="alert" />}

      <section className="pt-7 pb-4" aria-labelledby="versions-title">
        <div className="flex flex-col gap-4 pb-4 sm:flex-row sm:items-center sm:justify-between">
          <h2 id="versions-title" className="title-section">
            {p.versions}
          </h2>
          <ButtonLink href={`${path("analyze", lang)}?projet=${encodeURIComponent(tl.project.id)}`}>{p.addVersion}</ButtonLink>
        </div>
        <ol className="flex flex-col gap-3">
          {entries.map((e, i) => (
            <Step key={e.scan_id} e={e} first={i === entries.length - 1} t={t} lang={lang} />
          ))}
        </ol>
      </section>
    </>
  );
}

function Step({ e, first, t, lang }: { e: TimelineEntry; first: boolean; t: AppDict; lang: Lang }) {
  const p = t.project;
  const findings = e.counts ? e.counts.fail + e.counts.warn : 0;
  return (
    <li className="flex gap-5">
      <div className="flex flex-col items-center gap-2" aria-hidden="true">
        <span className="grid size-11 place-items-center rounded-lg bg-ink text-label text-accent">{e.label}</span>
        <span className="w-0.5 flex-1 bg-line" />
      </div>
      <article className="card flex min-w-0 flex-1 flex-col gap-3.5 px-6 py-5">
        <header>
          <h3 className="text-proof break-words text-ink">
            <span className="sr-only">{e.label} · </span>
            {e.filename}
          </h3>
          <p className="text-small text-muted">
            {t.common.date(e.created_at)}
            {e.engine_version && ` · ${t.report.engine(e.engine_version).replace(/\.$/, "")}`}
          </p>
        </header>
        {running(e.status) ? (
          <p className="text-body text-muted">{t.processing.running}</p>
        ) : first || !e.diff ? (
          <Col title={p.first} tone="text-success" items={[p.firstText(findings)]} />
        ) : (
          <div className="grid gap-4 md:grid-cols-2">
            <Col title={p.fixed} tone="text-success" items={e.diff.resolved?.length ? titles(e.diff.resolved, lang) : [p.none]} />
            <Col title={p.added} tone="text-warning" items={e.diff.introduced?.length ? titles(e.diff.introduced, lang) : [p.noneNew]} />
          </div>
        )}
        <a className="link self-start" href={`${path("report", lang)}?id=${encodeURIComponent(e.scan_id)}`}>
          {p.open}
          <span className="sr-only"> · {e.label}</span>
        </a>
      </article>
    </li>
  );
}

// The findings' titles in the reader's language (the engine's English text
// for an unknown code).
const titles = (fs: Finding[], lang: Lang) => fs.map((f) => translateFinding(lang, f.code, f.params)?.title ?? f.title);

function Col({ title, tone, items }: { title: string; tone: string; items: string[] }) {
  return (
    <div className="flex flex-col gap-2">
      <h4 className={`text-micro uppercase ${tone}`}>{title}</h4>
      <ul className="flex flex-col gap-1.5">
        {items.map((i) => (
          <li key={i} className="text-body text-ink">
            {i}
          </li>
        ))}
      </ul>
    </div>
  );
}
