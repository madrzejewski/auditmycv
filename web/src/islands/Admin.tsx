// Admin dashboard: queue, workers, accounts, audit log, maintenance. Every
// call is checked by the API (admins only, 404 otherwise) and every change is
// written to the audit log there; this page only shows and asks.
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { adminDict, type AdminDict } from "../i18n/admin";
import type { AppDict } from "../i18n/app";
import { path, type Lang } from "../i18n/routes";
import { admin, api, ApiError, type AdminRun, type AuditEntry, type PurgeReport } from "../lib/api";
import { useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { Button, Field, Intro, LinkButton, Live, Message, Status } from "./ui";

const TABS = ["overview", "runs", "runners", "users", "audit", "maintenance"] as const;
type TabKey = (typeof TABS)[number];

type Ctx = { a: AdminDict; t: AppDict; lang: Lang; go: (tab: TabKey, opts?: { state?: string; user?: string }) => void };

export default function Admin({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const a = adminDict[lang];
  const [load, reload] = useLoad(async () => {
    const me = await api.me();
    if (!me.user) throw new ApiError(401, "unauthenticated", "");
    return me;
  }, []);
  return (
    <>
      <Intro eyebrow={a.eyebrow} title={a.title} lead={a.lead} />
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(me) => (me.user?.admin && !me.impersonator ? <Dashboard a={a} t={t} lang={lang} /> : <Message tone="error" title={a.forbidden} />)}
      </Gate>
    </>
  );
}

function initialTab(): TabKey {
  const h = location.hash.slice(1);
  return (TABS as readonly string[]).includes(h) ? (h as TabKey) : "overview";
}

function Dashboard({ a, t, lang }: { a: AdminDict; t: AppDict; lang: Lang }) {
  const [active, setActive] = useState<TabKey>(initialTab);
  const [runState, setRunState] = useState("stuck");
  const [userId, setUserId] = useState<string | null>(null);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const base = useId();

  function select(tab: TabKey, focus = false) {
    setActive(tab);
    history.replaceState(null, "", `#${tab}`);
    if (focus) refs.current[TABS.indexOf(tab)]?.focus();
  }
  const go: Ctx["go"] = (tab, opts) => {
    if (opts?.state !== undefined) setRunState(opts.state);
    if (opts?.user !== undefined) setUserId(opts.user);
    select(tab);
  };
  function onKey(e: KeyboardEvent) {
    const i = TABS.indexOf(active);
    const last = TABS.length - 1;
    const next = { ArrowRight: i === last ? 0 : i + 1, ArrowLeft: i === 0 ? last : i - 1, Home: 0, End: last }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    select(TABS[next]!, true);
  }
  const ctx: Ctx = { a, t, lang, go };
  return (
    <div className="flex flex-col gap-5 pb-10">
      <div role="tablist" aria-label={a.tabsLabel} className="-mx-1 flex gap-1 overflow-x-auto border-b border-line px-1" onKeyDown={onKey}>
        {TABS.map((k, i) => (
          <button
            key={k}
            ref={(el) => {
              refs.current[i] = el;
            }}
            id={`${base}-tab-${k}`}
            role="tab"
            type="button"
            aria-selected={k === active}
            aria-controls={`${base}-panel-${k}`}
            tabIndex={k === active ? 0 : -1}
            onClick={() => select(k)}
            className={`-mb-px shrink-0 rounded-t-lg border-b-2 px-3.5 py-2.5 text-label whitespace-nowrap transition-colors ${
              k === active ? "border-brand text-brand" : "border-transparent text-muted hover:text-ink"
            }`}
          >
            {a.tabs[k]}
          </button>
        ))}
      </div>
      <div id={`${base}-panel-${active}`} role="tabpanel" aria-labelledby={`${base}-tab-${active}`} className="flex flex-col gap-5">
        {active === "overview" && <Overview c={ctx} />}
        {active === "runs" && <Runs c={ctx} state={runState} setState={setRunState} />}
        {active === "runners" && <Runners c={ctx} />}
        {active === "users" && (userId ? <UserDetail c={ctx} id={userId} back={() => setUserId(null)} /> : <Users c={ctx} open={setUserId} />)}
        {active === "audit" && <Audit c={ctx} />}
        {active === "maintenance" && <Maintenance c={ctx} />}
      </div>
    </div>
  );
}

// --- helpers ------------------------------------------------------------------

function fmtDate(lang: Lang, iso: string | null | undefined, never: string) {
  if (!iso) return never;
  return new Intl.DateTimeFormat(lang === "fr" ? "fr-FR" : "en-GB", { dateStyle: "short", timeStyle: "medium" }).format(new Date(iso));
}

function fmtMs(ms: number | null | undefined) {
  if (ms == null) return "–";
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}

function since(lang: Lang, iso: string | null) {
  if (!iso) return "–";
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: "auto" });
  if (s < 60) return rtf.format(-s, "second");
  if (s < 3600) return rtf.format(-Math.round(s / 60), "minute");
  if (s < 86400) return rtf.format(-Math.round(s / 3600), "hour");
  return rtf.format(-Math.round(s / 86400), "day");
}

function Table({ head, children, narrow }: { head: string[]; children: ReactNode; narrow?: boolean }) {
  return (
    <div className="overflow-x-auto rounded-xl bg-white ring-1 ring-line">
      <table className={`w-full text-left text-small ${narrow ? "" : "min-w-[48rem]"}`}>
        <thead className="bg-page text-label text-ink">
          <tr>
            {head.map((h) => (
              <th key={h} scope="col" className="px-3 py-2.5 whitespace-nowrap">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

function Td({ children, className }: { children: ReactNode; className?: string }) {
  return <td className={`border-t border-line px-3 py-2.5 align-top text-ink ${className ?? ""}`}>{children}</td>;
}

function Stat({ label, value, help, tone }: { label: string; value: ReactNode; help?: string | undefined; tone?: "warning" | "error" | undefined }) {
  const color = tone === "error" ? "text-error" : tone === "warning" ? "text-warning" : "text-ink";
  return (
    <div className="card flex flex-col gap-1 p-4">
      <dt className="text-small text-muted">{label}</dt>
      <dd className={`text-h2 ${color}`}>{value}</dd>
      {help && <dd className="text-small text-muted">{help}</dd>}
    </div>
  );
}

function Section({ title, children, aside }: { title: string; children: ReactNode; aside?: ReactNode }) {
  const id = useId();
  return (
    <section className="flex flex-col gap-3" aria-labelledby={id}>
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h2 id={id} className="text-h3 text-ink">
          {title}
        </h2>
        {aside}
      </div>
      {children}
    </section>
  );
}

function runTone(status: string): "success" | "warning" | "error" | "info" {
  return status === "done" ? "success" : status === "failed" ? "error" : status === "running" ? "info" : "warning";
}

// --- overview -------------------------------------------------------------------

function Overview({ c }: { c: Ctx }) {
  const { a, t, lang, go } = c;
  const o = a.overview;
  const [load, reload] = useLoad(() => admin.overview(), [], () => true, 10_000);
  return (
    <Gate load={load} t={t} lang={lang} onRetry={reload}>
      {(d) => (
        <>
          <p className="text-small text-muted">{a.autoRefresh}</p>
          <Section title={o.queue}>
            <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
              <Stat label={o.queued} value={d.queued} help={d.oldest_queued ? `${o.oldest} : ${since(lang, d.oldest_queued)}` : undefined} />
              <Stat label={o.running} value={d.running} />
              <Stat label={o.stuck} value={d.stuck} help={o.stuckHelp} tone={d.stuck > 0 ? "error" : undefined} />
              <Stat label={o.runners} value={`${d.runners_alive} / ${d.runners_total}`} tone={d.runners_alive === 0 ? "error" : undefined} />
            </dl>
            <div className="flex flex-wrap gap-x-6 gap-y-2">
              <LinkButton onClick={() => go("runs", { state: "stuck" })}>{o.seeStuck}</LinkButton>
              <LinkButton onClick={() => go("runs", { state: "failed" })}>{o.seeFailed}</LinkButton>
            </div>
          </Section>
          <div className="grid gap-5 lg:grid-cols-2">
            <Section title={o.runs24h}>
              <ul className="flex flex-wrap gap-2">
                {Object.entries(d.runs_24h).length === 0 && <li className="text-body text-muted">{a.none}</li>}
                {Object.entries(d.runs_24h).map(([k, n]) => (
                  <li key={k}>
                    <Status tone={runTone(k)}>
                      {a.runs.states[k] ?? k} · {n}
                    </Status>
                  </li>
                ))}
              </ul>
            </Section>
            <Section title={o.errors24h}>
              {Object.keys(d.errors_24h).length === 0 ? (
                <p className="text-body text-muted">{o.noErrors}</p>
              ) : (
                <Table head={[a.runs.error, "#"]} narrow>
                  {Object.entries(d.errors_24h)
                    .sort((x, y) => y[1] - x[1])
                    .map(([code, n]) => (
                      <tr key={code}>
                        <Td>
                          <code>{code || "–"}</code>
                          {t.errors[code] && <span className="block text-muted">{t.errors[code]}</span>}
                        </Td>
                        <Td>{n}</Td>
                      </tr>
                    ))}
                </Table>
              )}
            </Section>
          </div>
          <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
            <Stat label={o.users} value={d.users} help={`+${d.users_today} ${o.today}`} />
            <Stat label={o.scans} value={d.scans} help={`+${d.scans_today} ${o.today} · ${o.anon} ${d.anon_scans}`} />
            <Stat label={o.shared} value={d.shared} />
            <Stat label={o.pendingPurge} value={d.pending_purge} tone={d.pending_purge > 0 ? "warning" : undefined} />
            <Stat label={o.engine} value={d.engine ?? "–"} />
            <Stat label={o.jobs} value={d.pending_jobs} />
            <Stat label={o.failedJobs} value={d.failed_jobs_24h} tone={d.failed_jobs_24h > 0 ? "warning" : undefined} />
            <Stat label={o.audit} value={d.audit_today} />
          </dl>
        </>
      )}
    </Gate>
  );
}

// --- runs ------------------------------------------------------------------------

function Runs({ c, state, setState }: { c: Ctx; state: string; setState: (s: string) => void }) {
  const { a, t, lang } = c;
  const r = a.runs;
  const [scan, setScan] = useState("");
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const act = useAction(t);
  const [load, reload] = useLoad(() => admin.runs(state, query), [state, query], () => true, 10_000);
  const selectId = useId();

  async function action(fn: () => Promise<void>, msg: string) {
    setDone(null);
    if ((await act.run(() => fn().then(() => true))) === true) {
      setDone(msg);
      reload();
    }
  }
  return (
    <>
      <form
        className="flex flex-wrap items-end gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          setQuery(scan.trim());
        }}
      >
        <div className="flex flex-col gap-2">
          <label htmlFor={selectId} className="text-label text-ink">
            {r.state}
          </label>
          <select id={selectId} className="field min-w-48 pr-8" value={state} onChange={(e) => setState(e.target.value)}>
            {Object.entries(r.states).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <Field label={r.scan} value={scan} onChange={(e) => setScan(e.target.value)} className="min-w-72 flex-1" />
        <Button type="submit" arrow={false}>
          {r.filter}
        </Button>
      </form>
      {done && <Live>{done}</Live>}
      {act.error && <Message tone="error" title={act.error} role="alert" />}
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(d) =>
          d.runs.length === 0 ? (
            <p className="text-body text-muted">{a.none}</p>
          ) : (
            <Table head={[r.created, r.file, r.user, r.status, r.error, r.attempts, r.runner, r.duration, r.actions]}>
              {d.runs.map((run) => (
                <RunRow key={run.id} run={run} c={c} open={open === run.id} toggle={() => setOpen(open === run.id ? null : run.id)} act={action} pending={act.pending} />
              ))}
            </Table>
          )
        }
      </Gate>
    </>
  );
}

function RunRow({ run, c, open, toggle, act, pending }: { run: AdminRun; c: Ctx; open: boolean; toggle: () => void; act: (fn: () => Promise<void>, msg: string) => void; pending: boolean }) {
  const { a, lang, go } = c;
  const r = a.runs;
  const waiting = run.status === "queued" || run.status === "running";
  return (
    <>
      <tr>
        <Td className="whitespace-nowrap">
          {fmtDate(lang, run.created_at, a.never)}
          <span className="block text-muted">{since(lang, run.created_at)}</span>
        </Td>
        <Td className="max-w-56 break-words">
          {run.filename}
          <code className="block text-micro text-muted">{run.scan_id}</code>
        </Td>
        <Td className="break-all">{run.user_email ? <LinkButton onClick={() => go("users", { user: run.user_id ?? "" })}>{run.user_email}</LinkButton> : a.anonymous}</Td>
        <Td>
          <Status tone={runTone(run.status)}>{a.runs.states[run.status] ?? run.status}</Status>
        </Td>
        <Td>{run.error_code ? <code>{run.error_code}</code> : "–"}</Td>
        <Td>{run.attempts}</Td>
        <Td>{run.runner_name ?? "–"}</Td>
        <Td className="whitespace-nowrap">{fmtMs(run.duration_ms)}</Td>
        <Td>
          <div className="flex flex-col items-start gap-1.5">
            <LinkButton aria-expanded={open} onClick={toggle}>
              {open ? r.hide : r.details}
            </LinkButton>
            {run.status !== "done" && (
              <LinkButton disabled={pending} onClick={() => act(() => admin.requeue(run.id), r.requeued)}>
                {r.requeue}
              </LinkButton>
            )}
            {waiting && (
              <LinkButton disabled={pending} onClick={() => act(() => admin.cancel(run.id), r.cancelled)}>
                {r.cancel}
              </LinkButton>
            )}
          </div>
        </Td>
      </tr>
      {open && (
        <tr>
          <td colSpan={9} className="border-t border-line bg-page p-3">
            <RunDetail id={run.id} c={c} />
          </td>
        </tr>
      )}
    </>
  );
}

function RunDetail({ id, c }: { id: string; c: Ctx }) {
  const { a, t, lang } = c;
  const r = a.runs;
  const [load, reload] = useLoad(() => admin.run(id), [id]);
  return (
    <Gate load={load} t={t} lang={lang} onRetry={reload}>
      {(d) => (
        <div className="flex flex-col gap-3">
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-small">
            <dt className="text-muted">id</dt>
            <dd>
              <code>{d.run.id}</code>
            </dd>
            <dt className="text-muted">{r.pdf}</dt>
            <dd>{d.pdf_present ? a.yes : a.no}</dd>
            <dt className="text-muted">{r.engine}</dt>
            <dd>{d.run.engine_version}</dd>
            <dt className="text-muted">{r.lease}</dt>
            <dd>{fmtDate(lang, d.run.lease_until, "–")}</dd>
            <dt className="text-muted">{r.scanStatus}</dt>
            <dd>{d.run.scan_status}</dd>
          </dl>
          <p className="text-label text-ink">{r.report}</p>
          {d.report ? (
            <pre className="max-h-96 overflow-auto rounded-lg bg-ink p-4 text-micro whitespace-pre-wrap text-white">{JSON.stringify(d.report, null, 2)}</pre>
          ) : (
            <p className="text-small text-muted">{r.noReport}</p>
          )}
        </div>
      )}
    </Gate>
  );
}

// --- runners ---------------------------------------------------------------------

function Runners({ c }: { c: Ctx }) {
  const { a, t, lang } = c;
  const r = a.runners;
  const act = useAction(t);
  const [load, reload] = useLoad(() => admin.runners(), [], () => true, 10_000);
  return (
    <>
      <p className="text-small text-muted">
        {r.disableHelp} {a.autoRefresh}
      </p>
      {act.error && <Message tone="error" title={act.error} role="alert" />}
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(d) =>
          d.runners.length === 0 ? (
            <p className="text-body text-muted">{a.none}</p>
          ) : (
            <Table head={[r.name, r.state, r.lastSeen, r.ip, r.engines, r.running, r.day, r.week, r.avg, ""]}>
              {d.runners.map((x) => (
                <tr key={x.id}>
                  <Td>
                    {x.name}
                    <code className="block text-micro text-muted">{x.id}</code>
                  </Td>
                  <Td>
                    <Status tone={!x.enabled ? "warning" : x.alive ? "success" : "error"}>{!x.enabled ? r.disabled : x.alive ? r.alive : r.silent}</Status>
                  </Td>
                  <Td className="whitespace-nowrap">{x.last_seen_at ? since(lang, x.last_seen_at) : a.never}</Td>
                  <Td>{x.last_ip ?? "–"}</Td>
                  <Td>{(x.capabilities ?? []).map((cap) => cap.version).join(", ") || "–"}</Td>
                  <Td>{x.running}</Td>
                  <Td>
                    {x.done_24h} / <span className={x.failed_24h ? "text-error" : ""}>{x.failed_24h}</span>
                  </Td>
                  <Td>
                    {x.done_7d} / <span className={x.failed_7d ? "text-error" : ""}>{x.failed_7d}</span>
                  </Td>
                  <Td className="whitespace-nowrap">
                    {fmtMs(x.avg_ms)} / {fmtMs(x.p95_ms)}
                  </Td>
                  <Td>
                    <LinkButton
                      disabled={act.pending}
                      onClick={async () => {
                        if ((await act.run(() => admin.setRunner(x.id, !x.enabled).then(() => true))) === true) reload();
                      }}
                    >
                      {x.enabled ? r.disable : r.enable}
                    </LinkButton>
                  </Td>
                </tr>
              ))}
            </Table>
          )
        }
      </Gate>
    </>
  );
}

// --- users -------------------------------------------------------------------------

function Users({ c, open }: { c: Ctx; open: (id: string) => void }) {
  const { a, t, lang } = c;
  const u = a.users;
  const [q, setQ] = useState("");
  const [query, setQuery] = useState("");
  const [load, reload] = useLoad(() => admin.users(query), [query]);
  return (
    <>
      <form
        className="flex flex-wrap items-end gap-4"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          setQuery(q.trim());
        }}
      >
        <Field label={u.search} type="search" value={q} onChange={(e) => setQ(e.target.value)} className="min-w-72 flex-1" />
        <Button type="submit" arrow={false}>
          {u.searchButton}
        </Button>
      </form>
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(d) =>
          d.users.length === 0 ? (
            <p className="text-body text-muted">{a.none}</p>
          ) : (
            <Table head={[u.email, u.created, u.lastLogin, u.scans, ""]}>
              {d.users.map((x) => (
                <tr key={x.id}>
                  <Td className="break-all">
                    {x.email}
                    {x.admin && <span className="ml-2 text-micro text-brand uppercase">{u.admin}</span>}
                    {!x.verified && <span className="block text-muted">{u.verified} : {a.no}</span>}
                  </Td>
                  <Td className="whitespace-nowrap">{fmtDate(lang, x.created_at, a.never)}</Td>
                  <Td className="whitespace-nowrap">
                    {fmtDate(lang, x.last_login_at, a.never)}
                    {x.last_ip && <span className="block text-muted">{x.last_ip}</span>}
                  </Td>
                  <Td>{x.scans}</Td>
                  <Td>
                    <LinkButton onClick={() => open(x.id)}>
                      {u.open}
                      <span className="sr-only"> {x.email}</span>
                    </LinkButton>
                  </Td>
                </tr>
              ))}
            </Table>
          )
        }
      </Gate>
    </>
  );
}

function UserDetail({ c, id, back }: { c: Ctx; id: string; back: () => void }) {
  const { a, t, lang } = c;
  const u = a.users;
  const [load, reload] = useLoad(() => admin.user(id), [id]);
  const [done, setDone] = useState<string | null>(null);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const act = useAction(t);

  async function run(fn: () => Promise<void>, msg: string, after?: () => void) {
    setDone(null);
    if ((await act.run(() => fn().then(() => true))) === true) {
      setDone(msg);
      after?.();
    }
  }
  return (
    <>
      <LinkButton className="self-start" onClick={back}>
        ← {u.back}
      </LinkButton>
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(d) => {
          const x = d.user;
          return (
            <div className="flex flex-col gap-6">
              <Section title={x.email}>
                <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
                  <Stat label={u.created} value={<span className="text-body">{fmtDate(lang, x.created_at, a.never)}</span>} />
                  <Stat label={u.lastLogin} value={<span className="text-body">{fmtDate(lang, x.last_login_at, a.never)}</span>} help={x.last_ip ?? undefined} />
                  <Stat label={u.scans} value={x.scans} help={`${u.projects} ${x.projects} · ${u.shared} ${x.shared}`} />
                  <Stat label={u.verified} value={<span className="text-body">{x.verified ? a.yes : a.no}</span>} help={`${u.password} : ${x.has_password ? a.yes : a.no}`} />
                </dl>
                <code className="text-micro text-muted">{x.id}</code>
              </Section>

              {done && <Live>{done}</Live>}
              {act.error && <Message tone="error" title={act.error} role="alert" />}

              {x.admin ? (
                <Message tone="info" title={u.adminNote} />
              ) : (
                <Section title={u.actions}>
                  <div className="grid gap-4 lg:grid-cols-2">
                    <div className="card flex flex-col gap-3 p-5">
                      <Button
                        className="self-start"
                        disabled={act.pending}
                        onClick={() =>
                          run(
                            () => admin.impersonate(x.id),
                            "",
                            () => {
                              location.href = path("reports", lang);
                            },
                          )
                        }
                      >
                        {u.impersonate}
                      </Button>
                      <p className="text-small text-muted">{u.impersonateHelp}</p>
                      <div className="flex flex-col gap-1 border-t border-line pt-3">
                        <LinkButton className="self-start" disabled={act.pending} onClick={() => run(() => admin.sendReset(x.id), u.resetSent)}>
                          {u.reset}
                        </LinkButton>
                        <p className="text-small text-muted">{u.resetHelp}</p>
                      </div>
                      <div className="flex flex-col gap-1 border-t border-line pt-3">
                        <LinkButton className="self-start" disabled={act.pending} onClick={() => run(() => admin.revoke(x.id), u.revoked)}>
                          {u.revoke}
                        </LinkButton>
                      </div>
                      <div className="flex flex-col gap-1 border-t border-line pt-3">
                        <a className="link self-start" href={admin.exportURL(x.id)} download>
                          {u.export}
                        </a>
                        <p className="text-small text-muted">{u.exportHelp}</p>
                      </div>
                    </div>
                    <div className="card flex flex-col gap-4 p-5">
                      <form
                        className="flex flex-col gap-3"
                        onSubmit={(e) => {
                          e.preventDefault();
                          run(() => admin.setEmail(x.id, email), u.emailSaved, () => {
                            setEmail("");
                            reload();
                          });
                        }}
                      >
                        <p className="text-label text-ink">{u.editEmail}</p>
                        <Field label={u.newEmail} type="email" required value={email} onChange={(e) => setEmail(e.target.value)} help={u.emailHelp} autoComplete="off" />
                        <Button type="submit" className="self-start" arrow={false} disabled={act.pending}>
                          {u.saveEmail}
                        </Button>
                      </form>
                      <form
                        className="flex flex-col gap-3 border-t border-line pt-4"
                        onSubmit={(e) => {
                          e.preventDefault();
                          run(() => admin.setPassword(x.id, password), u.passwordSaved, () => {
                            setPassword("");
                            reload();
                          });
                        }}
                      >
                        <p className="text-label text-ink">{u.setPassword}</p>
                        <Field label={u.newPassword} type="password" required minLength={10} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} help={u.passwordHelp} autoComplete="new-password" />
                        <Button type="submit" className="self-start" arrow={false} disabled={act.pending}>
                          {u.savePassword}
                        </Button>
                      </form>
                    </div>
                  </div>
                  <form
                    className="flex flex-col gap-3 rounded-xl border border-error p-5"
                    onSubmit={(e) => {
                      e.preventDefault();
                      run(() => admin.deleteUser(x.id, confirm), u.deleted, () => {
                        setConfirm("");
                        back();
                      });
                    }}
                  >
                    <p className="text-label text-error">{u.delete}</p>
                    <Field label={u.confirm} value={confirm} onChange={(e) => setConfirm(e.target.value)} help={u.deleteHelp(x.email)} autoComplete="off" />
                    <Button type="submit" className="self-start bg-error hover:bg-error" arrow={false} disabled={act.pending || confirm.trim().toLowerCase() !== x.email.toLowerCase()}>
                      {u.deleteButton}
                    </Button>
                  </form>
                </Section>
              )}

              <Section title={u.scansTitle}>
                {d.scans.length === 0 ? (
                  <p className="text-body text-muted">{a.none}</p>
                ) : (
                  <Table head={[u.scanCreated, u.scanFile, u.scanStatus, u.scanScore, u.scanFlags, u.scanExpires]}>
                    {d.scans.map((s) => (
                      <tr key={s.id}>
                        <Td className="whitespace-nowrap">{fmtDate(lang, s.created_at, a.never)}</Td>
                        <Td className="max-w-56 break-words">
                          {s.filename}
                          <code className="block text-micro text-muted">{s.id}</code>
                        </Td>
                        <Td>
                          {s.status}
                          {s.error_code && <code className="block text-error">{s.error_code}</code>}
                        </Td>
                        <Td>{s.score ?? "–"}</Td>
                        <Td>{[s.keep && u.kept, s.shared && u.sharedFlag].filter(Boolean).join(", ") || "–"}</Td>
                        <Td className="whitespace-nowrap">{fmtDate(lang, s.expires_at, "–")}</Td>
                      </tr>
                    ))}
                  </Table>
                )}
              </Section>

              <Section title={u.auditTitle}>
                <AuditTable entries={d.audit} c={c} />
              </Section>
            </div>
          );
        }}
      </Gate>
    </>
  );
}

// --- audit ---------------------------------------------------------------------------

function AuditTable({ entries, c }: { entries: AuditEntry[]; c: Ctx }) {
  const { a, lang } = c;
  const x = a.audit;
  if (entries.length === 0) return <p className="text-body text-muted">{a.none}</p>;
  return (
    <Table head={[x.when, x.actionCol, x.actor, x.subject, x.targetCol, x.ipCol, x.details]}>
      {entries.map((e) => (
        <tr key={e.id}>
          <Td className="whitespace-nowrap">{fmtDate(lang, e.created_at, "")}</Td>
          <Td>
            <code className={e.action.startsWith("admin_") ? "text-brand" : e.action.endsWith("_failed") ? "text-error" : ""}>{e.action}</code>
          </Td>
          <Td className="break-all">{e.actor_email ?? "–"}</Td>
          <Td>
            <code className="text-micro">{e.user_id ?? "–"}</code>
          </Td>
          <Td>
            <code className="text-micro">{e.target ?? "–"}</code>
          </Td>
          <Td className="whitespace-nowrap">{e.ip ?? "–"}</Td>
          <Td className="max-w-80 break-all">
            <code className="text-micro">{Object.keys(e.details ?? {}).length ? JSON.stringify(e.details) : ""}</code>
            {e.user_agent && <span className="block text-micro text-muted">{e.user_agent}</span>}
          </Td>
        </tr>
      ))}
    </Table>
  );
}

function Audit({ c }: { c: Ctx }) {
  const { a, t } = c;
  const x = a.audit;
  const empty = { user: "", ip: "", action: "", target: "" };
  const [form, setForm] = useState(empty);
  const [filter, setFilter] = useState(empty);
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [more, setMore] = useState(false);
  const act = useAction(t);

  async function fetchPage(f: typeof empty, before?: number) {
    const res = await act.run(() => admin.audit(before === undefined ? f : { ...f, before }));
    if (!res) return;
    setEntries((prev) => (before === undefined ? res.entries : [...prev, ...res.entries]));
    setMore(res.entries.length === 100);
  }
  useEffect(() => {
    fetchPage(filter);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filter]);

  return (
    <>
      <p className="text-small text-muted">{x.retention}</p>
      <form
        className="grid items-end gap-4 md:grid-cols-[1fr_1fr_1fr_1fr_auto]"
        onSubmit={(e) => {
          e.preventDefault();
          setFilter({ ...form });
        }}
      >
        <Field label={x.user} value={form.user} onChange={(e) => setForm({ ...form, user: e.target.value })} />
        <Field label={x.ip} value={form.ip} onChange={(e) => setForm({ ...form, ip: e.target.value })} />
        <Field label={x.action} value={form.action} onChange={(e) => setForm({ ...form, action: e.target.value })} />
        <Field label={x.target} value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })} />
        <Button type="submit" arrow={false} disabled={act.pending}>
          {x.filter}
        </Button>
      </form>
      {act.error && <Message tone="error" title={act.error} role="alert" />}
      {act.pending && entries.length === 0 ? <Live>{t.common.loading}</Live> : <AuditTable entries={entries} c={c} />}
      {more && (
        <LinkButton className="self-start" disabled={act.pending} onClick={() => fetchPage(filter, entries[entries.length - 1]?.id)}>
          {x.more}
        </LinkButton>
      )}
    </>
  );
}

// --- maintenance ------------------------------------------------------------------------

const CLI = [
  "api users list [QUERY]",
  "api users show EMAIL",
  "api users export EMAIL [FILE]",
  "api users delete EMAIL --confirm EMAIL",
  "api users set-email EMAIL NEW_EMAIL",
  "api users set-password EMAIL [PASSWORD]",
  "api users revoke EMAIL",
  "api runs list [queued|running|failed|done|stuck] [LIMIT]",
  "api runs requeue RUN_ID",
  "api runs cancel RUN_ID",
  "api runs requeue-stuck [MINUTES]",
  "api purge",
  "api audit [-user EMAIL] [-ip IP] [-action PREFIX] [-target ID]",
  "api create-admin EMAIL [PASSWORD]",
  "api runners list | enable NAME | disable NAME",
  "api engine publish VERSION IMAGE | retire VERSION | list",
];

function Maintenance({ c }: { c: Ctx }) {
  const { a, t, lang } = c;
  const m = a.maintenance;
  const [confirming, setConfirming] = useState(false);
  const [report, setReport] = useState<PurgeReport | null>(null);
  const [jobState, setJobState] = useState<"pending" | "failed">("pending");
  const act = useAction(t);
  const [jobs, reloadJobs] = useLoad(() => admin.jobs(jobState), [jobState]);
  return (
    <>
      <Section title={m.purgeTitle}>
        <p className="max-w-[52rem] text-body text-muted">{m.purgeLead}</p>
        <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
          {!confirming ? (
            <Button arrow={false} onClick={() => setConfirming(true)}>
              {m.purgeButton}
            </Button>
          ) : (
            <>
              <Button
                arrow={false}
                disabled={act.pending}
                onClick={async () => {
                  const r = await act.run(() => admin.purge());
                  setConfirming(false);
                  if (r) setReport(r);
                }}
              >
                {m.purgeConfirm}
              </Button>
              <LinkButton onClick={() => setConfirming(false)}>{m.purgeCancel}</LinkButton>
            </>
          )}
        </div>
        {act.error && <Message tone="error" title={act.error} role="alert" />}
        {report && (
          <Message tone="success" title={m.purgeDone} role="status">
            <ul>
              {Object.entries(report).map(([k, n]) => (
                <li key={k}>
                  {n} {m.report[k] ?? k}
                </li>
              ))}
            </ul>
          </Message>
        )}
      </Section>

      <Section
        title={m.jobsTitle}
        aside={
          <div className="flex gap-4">
            {(["pending", "failed"] as const).map((s) => (
              <LinkButton key={s} aria-pressed={jobState === s} className={jobState === s ? "no-underline" : ""} onClick={() => setJobState(s)}>
                {s === "pending" ? m.jobsPending : m.jobsFailed}
              </LinkButton>
            ))}
          </div>
        }
      >
        <p className="text-small text-muted">{m.jobsLead}</p>
        <Gate load={jobs} t={t} lang={lang} onRetry={reloadJobs}>
          {(d) =>
            d.jobs.length === 0 ? (
              <p className="text-body text-muted">{a.none}</p>
            ) : (
              <Table head={["id", m.kind, m.state, m.attempt, m.created, m.lastError]}>
                {d.jobs.map((j) => (
                  <tr key={j.id}>
                    <Td>{j.id}</Td>
                    <Td>
                      <code>{j.kind}</code>
                    </Td>
                    <Td>{j.state}</Td>
                    <Td>
                      {j.attempt} / {j.max_attempts}
                    </Td>
                    <Td className="whitespace-nowrap">{fmtDate(lang, j.created_at, "")}</Td>
                    <Td className="max-w-96 break-words">
                      <code className="text-micro">{j.errors?.[j.errors.length - 1]?.error ?? "–"}</code>
                    </Td>
                  </tr>
                ))}
              </Table>
            )
          }
        </Gate>
      </Section>

      <Section title={m.cliTitle}>
        <p className="text-body text-muted">{m.cliLead}</p>
        <pre className="overflow-x-auto rounded-xl bg-ink p-5 text-small text-white">
          {"docker compose exec api /api …\n\n" + CLI.join("\n")}
        </pre>
      </Section>
    </>
  );
}
