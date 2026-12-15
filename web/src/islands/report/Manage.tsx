// "Gérer mon rapport": retention, sharing link, refresh with the current
// engine, deletion (with the confirmation screen of the mock-ups).
import { useState } from "react";
import type { AppDict } from "../../i18n/app";
import { api, type Scan } from "../../lib/api";
import { useAction } from "../hooks";
import { LinkButton, Live, Message } from "../ui";

/** True when semver `a` is newer than `b` (only offer a refresh to a newer engine). */
function newer(a: string, b: string) {
  const pa = a.split(".").map(Number);
  const pb = b.split(".").map(Number);
  for (let i = 0; i < 3; i++) if ((pa[i] ?? 0) !== (pb[i] ?? 0)) return (pa[i] ?? 0) > (pb[i] ?? 0);
  return false;
}

export function Manage({ scan, t, onChange, onDelete }: { scan: Scan; t: AppDict; onChange: () => void; onDelete: () => void }) {
  const { pending, error, run } = useAction(t);
  const [copied, setCopied] = useState(false);
  const account = scan.account;
  // Reload after every action: the server state is the reference.
  const act = async (fn: () => Promise<unknown>) => {
    await run(fn);
    onChange();
  };
  const refreshing = scan.runs?.some((r) => r.status === "queued" || r.status === "running");

  return (
    <section className="card flex flex-col gap-3 p-5" aria-labelledby="manage-title">
      <h2 id="manage-title" className="text-h3 text-ink">
        {t.report.manageTitle}
      </h2>
      {scan.share_url || scan.project_shared ? (
        <Message tone="info" title={t.report.sharedKeepTitle}>
          <p>{scan.share_url ? t.report.sharedKeep : t.report.projectSharedKeep}</p>
          <div className="mt-2 flex flex-wrap gap-x-6 gap-y-2">
            {scan.share_url && (
              <LinkButton disabled={pending} onClick={() => act(() => api.unshare(scan.id))}>
                {t.report.unshare}
              </LinkButton>
            )}
            <LinkButton onClick={onDelete}>{t.report.deleteReport}</LinkButton>
          </div>
        </Message>
      ) : (
        <p className="text-small text-muted">{scan.keep || !scan.expires_at ? t.report.kept : t.report.expires(t.common.date(scan.expires_at))}</p>
      )}
      {account && (
        <LinkButton disabled={pending} onClick={() => act(() => api.keep(scan.id, !scan.keep))}>
          {scan.keep ? t.report.unkeep : t.report.keep}
        </LinkButton>
      )}

      {account && (
        <div className="flex flex-col gap-2 border-t border-line pt-3">
          {scan.share_url ? (
            <>
              <p className="text-small text-muted">
                {t.report.shared}{" "}
                <a className="link text-small break-all" href={scan.share_url}>
                  {scan.share_url}
                </a>
              </p>
              <div className="flex flex-wrap gap-x-7 gap-y-2">
                <LinkButton
                  onClick={async () => {
                    await navigator.clipboard?.writeText(scan.share_url!);
                    setCopied(true);
                  }}
                >
                  {t.report.copy}
                </LinkButton>
                <LinkButton disabled={pending} onClick={() => act(() => api.unshare(scan.id))}>
                  {t.report.unshare}
                </LinkButton>
              </div>
              {copied && <Live>{t.report.copied}</Live>}
            </>
          ) : (
            <>
              <p className="text-small text-muted">
                {t.report.noShare}{" "}
                {scan.match && !scan.ai_cv?.injection_detected && !scan.ai_job?.injection_detected && t.report.publicMatch(scan.match.score)}
              </p>
              <LinkButton disabled={pending} onClick={() => act(() => api.share(scan.id))}>
                {t.report.share}
              </LinkButton>
            </>
          )}
        </div>
      )}

      {account && scan.engine_version && (
        <div className="flex flex-col gap-2 border-t border-line pt-3">
          <p className="text-small text-muted">{t.report.engine(scan.engine_version)}</p>
          {refreshing ? (
            <Live>{t.report.refreshing}</Live>
          ) : (
            scan.can_refresh &&
            scan.current_engine &&
            newer(scan.current_engine, scan.engine_version) && (
              <LinkButton disabled={pending} onClick={() => act(() => api.refresh(scan.id))}>
                {t.report.refresh(scan.current_engine)}
              </LinkButton>
            )
          )}
        </div>
      )}

      <div className="border-t border-line pt-3">
        <LinkButton onClick={onDelete}>{t.report.deleteReport}</LinkButton>
      </div>
      {error && <Message tone="error" title={error} role="alert" />}
    </section>
  );
}
