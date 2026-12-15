// "My account": credentials and data (export, deletion).
import { useState, type ReactNode } from "react";
import { api, ApiError, exportURL, type Me } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import type { AppDict } from "../i18n/app";
import { useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { Button, Field, Intro, Live, LinkButton, Message } from "./ui";

type Data = { me: Me & { user: NonNullable<Me["user"]> } };

export default function Account({ lang, eyebrow, title, lead }: { lang: Lang; eyebrow: string; title: string; lead: string }) {
  const t = useT(lang);
  const [load, reload] = useLoad<Data>(async () => {
    const me = await api.me();
    if (!me.user) throw new ApiError(401, "unauthenticated", "");
    return { me: me as Data["me"] };
  }, []);
  return (
    <>
      <Intro eyebrow={eyebrow} title={title} lead={lead} />
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(d) => (
          <div className="grid items-start gap-4 lg:grid-cols-2">
            {d.me.user.admin && !d.me.impersonator && (
              <a className="link lg:col-span-2" href={path("admin", lang)}>
                {t.account.adminLink}
              </a>
            )}
            <Credentials d={d} t={t} reload={reload} />
            <DataCard d={d} t={t} lang={lang} />
          </div>
        )}
      </Gate>
    </>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = `acc-${title.length}-${title.charCodeAt(0)}`;
  return (
    <section className="card flex flex-col gap-4 p-6" aria-labelledby={id}>
      <h2 id={id} className="text-h3 text-ink">
        {title}
      </h2>
      {children}
    </section>
  );
}

function Credentials({ d, t, reload }: { d: Data; t: AppDict; reload: () => void }) {
  const a = t.account;
  const u = d.me.user;
  const [password, setPassword] = useState("");
  const [done, setDone] = useState<string | null>(null);
  const pw = useAction(t);
  const mail = useAction(t);
  return (
    <Section title={a.credentials}>
      <div className="flex flex-col gap-1">
        <p className="text-label text-ink">{t.signIn.email}</p>
        <p className="text-body break-words text-ink">{u.email}</p>
        <p className="text-small text-muted">{u.verified ? a.emailHelpVerified : a.emailHelpUnverified}</p>
        {!u.verified && (
          <LinkButton className="self-start" disabled={mail.pending} onClick={async () => (await mail.run(() => api.resendVerify().then(() => true))) && setDone(a.resent)}>
            {a.resend}
          </LinkButton>
        )}
      </div>
      {u.verified && <form
        className="flex flex-col gap-3 border-t border-line pt-4"
        onSubmit={async (e) => {
          e.preventDefault();
          if (await pw.run(() => api.setPassword(password).then(() => true))) {
            setPassword("");
            setDone(a.passwordSaved);
            reload();
          }
        }}
      >
        <p className="text-label text-ink">{a.password}</p>
        <p className="text-small text-muted">{u.has_password ? a.passwordSet : a.passwordNone}</p>
        <Field label={a.newPassword} type="password" autoComplete="new-password" minLength={10} maxLength={128} value={password} error={pw.error} onChange={(e) => setPassword(e.target.value)} />
        <Button type="submit" className="self-start" disabled={pw.pending || password.length < 10}>
          {a.setPassword}
        </Button>
      </form>}
      {done && <Live>{done}</Live>}
      <LinkButton className="self-start border-t border-line pt-4" onClick={async () => (await api.logout(), window.location.assign("/"))}>
        {a.logout}
      </LinkButton>
    </Section>
  );
}

function DataCard({ d, t, lang }: { d: Data; t: AppDict; lang: Lang }) {
  const a = t.account;
  const [confirm, setConfirm] = useState("");
  const [deleted, setDeleted] = useState<number | null>(null);
  const del = useAction(t);
  const wipe = useAction(t);
  return (
    <Section title={a.data}>
      <p className="text-body text-muted">{a.dataText}</p>
      <div className="flex flex-col gap-3 sm:flex-row sm:gap-7">
        <a className="link" href={exportURL} download>
          {a.export}
        </a>
        <LinkButton disabled={wipe.pending} onClick={async () => {
          const r = await wipe.run(() => api.deleteAllScans());
          if (r) setDeleted(r.deleted);
        }}>
          {a.deleteAll}
        </LinkButton>
      </div>
      {deleted !== null && <Live>{a.deletedAll(deleted)}</Live>}
      {wipe.error && <Message tone="error" title={wipe.error} role="alert" />}
      <form
        className="flex flex-col gap-3"
        onSubmit={async (e) => {
          e.preventDefault();
          if (await del.run(() => api.deleteAccount(confirm.trim()).then(() => true))) {
            await api.logout().catch(() => undefined);
            window.location.assign(path("home", lang));
          }
        }}
      >
        <Message tone="error" title={a.deleteAccount}>
          {a.deleteAccountText}
        </Message>
        <Field label={a.confirmEmail} type="email" autoComplete="off" value={confirm} error={del.error} onChange={(e) => setConfirm(e.target.value)} />
        <button type="submit" className="link self-start text-error hover:text-error disabled:text-disabled-text" disabled={del.pending || confirm.trim().toLowerCase() !== d.me.user.email.toLowerCase()}>
          {a.deleteAccount}
        </button>
      </form>
    </Section>
  );
}
