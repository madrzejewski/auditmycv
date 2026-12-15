// "Mes rapports": today's quotas and the list of reports.
import { api, ApiError, type Me, type ScanListItem } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import type { AppDict } from "../i18n/app";
import { useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { Button, Intro, Message, Status } from "./ui";
import UploadFlow from "./UploadFlow";

type Data = { me: Me; scans: ScanListItem[] };

const busy = (s: ScanListItem["status"]) => s === "queued" || s === "running";

export default function Dashboard({ lang, eyebrow, title, lead }: { lang: Lang; eyebrow: string; title: string; lead: string }) {
  const t = useT(lang);
  const importing = useAction(t);
  const [load, reload] = useLoad<Data>(
    async () => {
      const me = await api.me();
      if (!me.user) throw new ApiError(401, "unauthenticated", "");
      return { me, scans: (await api.scans()).scans };
    },
    [],
    (d) => d.scans.some((s) => busy(s.status)),
    3000,
  );
  return (
    <>
      <Intro eyebrow={eyebrow} title={title} lead={lead} />
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {({ me, scans }) => (
          <>
            <Quotas me={me} t={t} />
            {me.can_import && me.user && (
              <section className="card mt-4 flex flex-col items-start gap-3 p-6">
                <h2 className="text-h3 text-ink">{t.dashboard.browserReports}</h2>
                <p className="text-body text-muted">{t.dashboard.importHelp}</p>
                <Button disabled={importing.pending} onClick={async () => {
                  const email = me.user?.email;
                  if (email && await importing.run(() => api.importScans(email))) reload();
                }}>{t.dashboard.importTo(me.user.email)}</Button>
                {importing.error && <Message tone="error" title={importing.error} role="alert" />}
              </section>
            )}
            {scans.length === 0 ? (
              <section className="flex flex-col gap-4 pt-7 pb-12" aria-labelledby="empty-title">
                <h2 id="empty-title" className="title-section">
                  {t.dashboard.emptyTitle}
                </h2>
                <p className="text-body text-muted">{t.dashboard.emptyText}</p>
                <UploadFlow lang={lang} />
              </section>
            ) : (
              <section className="flex flex-col gap-3 pt-7 pb-12" aria-labelledby="recent-title">
                <div className="flex items-end justify-between gap-4">
                  <h2 id="recent-title" className="title-section">
                    {t.dashboard.recent}
                  </h2>
                  <p className="text-small text-muted">{t.dashboard.count(scans.length)}</p>
                </div>
                <ul className="flex flex-col gap-3">
                  {scans.map((s) => (
                    <ReportCard key={s.id} scan={s} t={t} lang={lang} />
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
      </Gate>
    </>
  );
}

function Quotas({ me, t }: { me: Me; t: AppDict }) {
  const d = t.dashboard;
  const q = (used: number, max: number) => (me.unlimited ? d.unlimited : d.of(used, max));
  const items = [
    [d.quotaScans, q(me.usage.scan ?? 0, me.limits.scan ?? 0)],
    [d.quotaAi, q(me.usage.ai ?? 0, me.limits.ai ?? 0)],
  ];
  return (
    <div className="card flex flex-wrap items-center gap-x-10 gap-y-3 px-5 py-4.5">
      <dl className="flex flex-wrap gap-x-10 gap-y-3">
        {items.map(([k, v]) => (
          <div key={k} className="flex flex-col gap-0.5">
            <dt className="text-micro text-muted uppercase">{k}</dt>
            <dd className="text-proof text-ink">{v}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

function ReportCard({ scan, t, lang }: { scan: ScanListItem; t: AppDict; lang: Lang }) {
  const d = t.dashboard;
  const meta = [
    d.analyzed(t.common.date(scan.created_at)),
    scan.pages && t.common.pages(scan.pages),
    scan.keep ? d.kept : scan.expires_at && d.deletedOn(t.common.date(scan.expires_at)),
    scan.shared && d.shared,
  ].filter(Boolean);
  return (
    <li className="card flex flex-col gap-4 px-6 py-5 md:flex-row md:items-center">
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <h3 className="text-proof break-words text-ink">{scan.filename}</h3>
        <p className="text-small text-muted">{meta.join(" · ")}</p>
        {scan.status !== "done" && (
          <div className="pt-1">
            <Status tone={scan.status === "failed" ? "error" : "info"}>{d.statuses[scan.status]}</Status>
          </div>
        )}
      </div>
      <a className="link self-start md:self-center" href={`${path("report", lang)}?id=${encodeURIComponent(scan.id)}`}>
        {d.open}
        <span className="sr-only"> · {scan.filename}</span>
      </a>
    </li>
  );
}

