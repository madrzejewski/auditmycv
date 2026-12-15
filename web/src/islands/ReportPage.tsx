// Report page (?id=): progress while the analysis runs, then the report,
// the AI parts for accounts, and the report's management.
import { useEffect, useRef, useState } from "react";
import { api, ApiError, type Scan } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import { errorText, param, useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { Button, ButtonLink, Intro, LinkButton, Message } from "./ui";
import { Processing } from "./report/Processing";
import { Findings, Summary } from "./report/Findings";
import { ToolViews } from "./report/ToolViews";
import { Skills } from "./report/Skills";
import { donateUrl } from "../lib/site";
import { AiSummary, JobMatch } from "./report/Ai";
import { Manage } from "./report/Manage";

const running = (s?: string) => s === "queued" || s === "running";
const stillChanging = (s: Scan) =>
  running(s.status) || Object.values(s.ai_status).some(running) || (s.runs ?? []).some((r) => running(r.status));

export default function ReportPage({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const id = param("id") ?? "";
  const [load, reload] = useLoad(() => (id ? api.scan(id) : Promise.reject(new ApiError(404, "not_found", ""))), [id], stillChanging);
  const [view, setView] = useState<"report" | "confirm" | "deleted">("report");
  const top = useRef<HTMLDivElement>(null);

  // A new screen (confirmation, deleted): focus its title, as a page change would.
  useEffect(() => {
    top.current?.querySelector<HTMLElement>("h1")?.focus();
  }, [view]);

  return (
    <div ref={top}>
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(scan) =>
          view === "deleted" ? (
            <Intro eyebrow={t.confirm.eyebrow} title={t.confirm.deletedTitle} lead={t.confirm.deletedLead(scan.filename)}>
              <div className="pt-8">
                <ButtonLink href={path("analyze", lang)}>{t.report.analyzeAnother}</ButtonLink>
              </div>
            </Intro>
          ) : view === "confirm" ? (
            <Confirm scan={scan} lang={lang} onCancel={() => setView("report")} onDeleted={() => setView("deleted")} />
          ) : running(scan.status) ? (
            <Processing scan={scan} t={t} lang={lang} />
          ) : scan.status === "failed" ? (
            <>
              <Intro eyebrow={t.report.eyebrow(scan.filename)} title={t.report.failed} />
              <Message tone="error" title={t.upload.rejected} role="alert">
                {t.errors[scan.error_code ?? "internal"] ?? t.errors.internal}
              </Message>
              <div className="flex flex-wrap items-center gap-6 pt-6">
                <ButtonLink href={path("analyze", lang)}>{t.upload.chooseOther}</ButtonLink>
                {scan.owner && <LinkButton onClick={() => setView("confirm")}>{t.report.deleteReport}</LinkButton>}
              </div>
            </>
          ) : (
            <>
              <Intro
                eyebrow={t.report.eyebrow(scan.filename)}
                title={t.report.title}
                lead={t.report.summary(scan.counts?.fail ?? 0, scan.counts?.warn ?? 0, scan.counts?.ok ?? 0)}
              />
              <Summary scan={scan} t={t} />
              <Findings scan={scan} t={t} lang={lang} />
              <Skills scan={scan} t={t} lang={lang} onChange={reload} />
              <ToolViews scan={scan} t={t} />
              {scan.owner && <AiSummary scan={scan} t={t} lang={lang} onChange={reload} />}
              {scan.owner && <JobMatch scan={scan} t={t} onChange={reload} />}
              <div className="flex flex-col items-start gap-2.5 py-5">
                {scan.antivirus && (
                  <p className="text-small text-muted">{t.report.antivirus(scan.antivirus.engine, scan.antivirus.signatures)}</p>
                )}
                <p className="text-small text-muted">{t.report.limit}</p>
                <ButtonLink href={path("analyze", lang)}>{t.report.analyzeAnother}</ButtonLink>
              </div>
              {donateUrl && (
                <div className="mb-4 flex flex-col items-start gap-3 rounded-xl bg-info-bg p-5 md:flex-row md:items-center">
                  <div className="flex-1">
                    <p className="text-label text-ink">{t.donate.title}</p>
                    <p className="text-body text-ink">{t.donate.text}</p>
                  </div>
                  <a className="btn" href={donateUrl}>
                    {t.donate.cta}
                  </a>
                </div>
              )}
              {scan.owner ? (
                <Manage scan={scan} t={t} onChange={reload} onDelete={() => setView("confirm")} />
              ) : (
                <Message tone="info" title={t.report.readOnlyTitle}>
                  {t.report.readOnly}
                </Message>
              )}
            </>
          )
        }
      </Gate>
    </div>
  );
}

function Confirm({ scan, lang, onCancel, onDeleted }: { scan: Scan; lang: Lang; onCancel: () => void; onDeleted: () => void }) {
  const t = useT(lang);
  const { pending, error, run } = useAction(t);
  return (
    <Intro eyebrow={t.confirm.eyebrow} title={t.confirm.title} lead={t.confirm.lead(scan.filename)}>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-4 pt-8">
        <Button onClick={onCancel}>{t.confirm.keep}</Button>
        <LinkButton
          disabled={pending}
          onClick={async () => {
            if ((await run(() => api.deleteScan(scan.id).then(() => true))) === true) onDeleted();
          }}
        >
          {t.confirm.confirm}
        </LinkButton>
      </div>
      {error && <Message tone="error" title={error || errorText(t, null)} role="alert" />}
    </Intro>
  );
}
