// AI summary of the CV and comparison with a job ad (accounts only).
import { useState } from "react";
import type { AppDict } from "../../i18n/app";
import { path, type Lang } from "../../i18n/routes";
import { api, type Scan } from "../../lib/api";
import { useAction } from "../hooks";
import { Button, ButtonLink, Chip, Field, Live, Message } from "../ui";

const busy = (s?: string) => s === "queued" || s === "running";

export function AiSummary({ scan, t, lang, onChange }: { scan: Scan; t: AppDict; lang: Lang; onChange: () => void }) {
  const { pending, error, run } = useAction(t);
  const cv = scan.ai_cv;
  const anonymous = !scan.account;

  return (
    <section className="flex flex-col gap-4 py-5.5" aria-labelledby="ai-title">
      <h2 id="ai-title" className="text-h3 text-ink md:text-h2">
        {t.ai.title}
      </h2>
      {anonymous ? (
        <div className="card flex flex-col items-start gap-3 p-5">
          <p className="text-body text-muted">{t.ai.accountOnly}</p>
          <ButtonLink href={path("signIn", lang)}>{t.report.createAccount}</ButtonLink>
        </div>
      ) : cv ? (
        <div className="grid gap-4 lg:grid-cols-[1.6fr_1fr]">
          <div className="flex flex-col gap-3 rounded-xl bg-ink p-6 text-white">
            <p className="text-micro text-accent uppercase">{t.ai.summaryType}</p>
            {cv.headline && <p className="text-h3">{cv.headline}</p>}
            <p className="text-proof">{cv.summary}</p>
            <p className="text-small">{t.ai.check}</p>
          </div>
          <div className="card flex flex-col gap-3.5 p-6">
            <p className="text-micro text-brand uppercase">{t.ai.keywordsType}</p>
            <ul className="flex flex-wrap gap-2">
              {[...cv.keywords, ...cv.hard_skills].filter((k, i, a) => a.indexOf(k) === i).slice(0, 24).map((k) => (
                <Chip key={k} tone="neutral">
                  {k}
                </Chip>
              ))}
            </ul>
            <p className="text-small text-muted">{t.ai.keywordsHelp}</p>
          </div>
          {cv.injection_detected && <Message tone="warning" title={t.ai.injection} />}
          {(cv.strengths.length > 0 || (cv.improvements?.length ?? 0) > 0) && (
            <div className="grid gap-4 md:grid-cols-2 lg:col-span-2">
              <List title={t.ai.strengths} items={cv.strengths} />
              {cv.improvements && <List title={t.ai.improvements} items={cv.improvements} />}
            </div>
          )}
        </div>
      ) : busy(scan.ai_status.cv) ? (
        <Live>{t.ai.running}</Live>
      ) : (
        <div className="card flex flex-col items-start gap-3 p-5">
          <p className="text-body text-muted">{t.ai.runHelp}</p>
          <Button disabled={pending} onClick={async () => (await run(() => api.analyzeCV(scan.id))) && onChange()}>
            {t.ai.run}
          </Button>
          {error && <Message tone="error" title={error} role="alert" />}
        </div>
      )}
    </section>
  );
}

function List({ title, items }: { title: string; items: string[] }) {
  return (
    <div className="card p-5">
      <h3 className="text-label text-ink">{title}</h3>
      <ul className="mt-2 flex list-disc flex-col gap-1.5 pl-5 text-body text-ink">
        {items.map((i) => (
          <li key={i}>{i}</li>
        ))}
      </ul>
    </div>
  );
}

export function JobMatch({ scan, t, onChange }: { scan: Scan; t: AppDict; onChange: () => void }) {
  const [text, setText] = useState(scan.job_text ?? "");
  const { pending, error, run } = useAction(t);
  if (!scan.account) return null;
  const m = scan.match;
  const running = busy(scan.ai_status.match) || busy(scan.ai_status.job);
  const found = m ? [...m.must_found, ...m.nice_found] : [];
  const missing = m ? [...m.must_missing, ...m.nice_missing] : [];

  return (
    <section className="flex flex-col gap-3.5 py-5.5" aria-labelledby="match-title">
      <h2 id="match-title" className="text-h3 text-ink md:text-h2">
        {t.match.title}
      </h2>
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,32.5rem)_1fr]">
        <form
          className="card flex flex-col gap-4 p-6"
          onSubmit={async (e) => {
            e.preventDefault();
            if (await run(() => api.setJob(scan.id, text))) onChange();
          }}
        >
          <Field label={t.match.label} help={t.match.help} error={error} multiline rows={9} maxLength={15000} value={text} onChange={(e) => setText(e.target.value)} />
          <Button type="submit" disabled={pending || running || text.trim().length === 0} className="self-start">
            {t.match.run}
          </Button>
        </form>
        <div className="flex flex-col gap-4">
        <JobKeywords scan={scan} t={t} />
        {running ? (
          <Live>{t.match.running}</Live>
        ) : (
          m && (
            <div className="card flex flex-col gap-4 p-6" aria-live="polite">
              <p className="text-micro text-brand uppercase">{t.match.type}</p>
              <p className="text-h3 text-ink">{t.match.covered(found.length, found.length + missing.length)}</p>
              {found.length > 0 && <Group title={t.match.found} items={found} tone="found" />}
              {missing.length > 0 && <Group title={t.match.missing} items={missing} tone="missing" />}
              {m.ai?.advice && m.ai.advice.length > 0 ? (
                <Message tone="info" title={t.match.advice}>
                  <ul className="flex list-disc flex-col gap-1 pl-5">
                    {m.ai.advice.map((a) => (
                      <li key={a}>{a}</li>
                    ))}
                  </ul>
                </Message>
              ) : null}
              <p className="text-small text-muted">{t.match.limit}</p>
            </div>
          )
        )}
        </div>
      </div>
    </section>
  );
}

function Group({ title, items, tone }: { title: string; items: string[]; tone: "found" | "missing" }) {
  return (
    <div className="flex flex-col gap-2">
      <h3 className="text-label text-ink">{title}</h3>
      <ul className="flex flex-wrap gap-2">
        {items.map((i) => (
          <Chip key={i} tone={tone}>
            {i}
          </Chip>
        ))}
      </ul>
    </div>
  );
}

/** Keywords of the job ad (catalogue, no AI) and whether the CV has them. */
function JobKeywords({ scan, t }: { scan: Scan; t: AppDict }) {
  const job = scan.job_skills ?? [];
  if (job.length === 0) return null;
  const cv = new Set((scan.skills ?? []).map((k) => k.id));
  const found = job.filter((k) => cv.has(k.id)).map((k) => k.name);
  const missing = job.filter((k) => !cv.has(k.id)).map((k) => k.name);
  return (
    <div className="card flex flex-col gap-4 p-6">
      <p className="text-micro text-brand uppercase">{t.skills.jobTitle}</p>
      <p className="text-h3 text-ink">{t.match.covered(found.length, job.length)}</p>
      {found.length > 0 && <Group title={t.skills.jobFound} items={found} tone="found" />}
      {missing.length > 0 && <Group title={t.skills.jobMissing} items={missing} tone="missing" />}
    </div>
  );
}
