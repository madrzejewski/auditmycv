// Sign in / sign up: a magic link by email (creates the account if needed),
// or a password for those who set one.
import { useEffect, useRef, useState } from "react";
import { api } from "../lib/api";
import { solveCaptcha } from "../lib/captcha";
import { path, type Lang } from "../i18n/routes";
import { param, useAction, useT } from "./hooks";
import { Button, Field, LinkButton, Message, Icon } from "./ui";

function nextUrl(lang: Lang) {
  const next = param("next");
  // Only same-site paths: never redirect to another origin.
  return next && next.startsWith("/") && !next.startsWith("//") ? next : path("reports", lang);
}

export default function SignIn({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const s = t.signIn;
  const [mode, setMode] = useState<"link" | "password" | "sent">("link");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const { pending, error, setError, run } = useAction(t);
  const title = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (mode !== "link") title.current?.focus();
  }, [mode]);

  async function send() {
    if ((await run(async () => api.magicRequest(email.trim(), await solveCaptcha()))) !== undefined) setMode("sent");
  }

  async function login() {
    if ((await run(async () => api.login(email.trim(), password, await solveCaptcha()))) !== undefined) {
      await api.me().catch(() => undefined);
      window.location.assign(nextUrl(lang));
    }
  }

  return (
    <div className="card flex flex-col gap-5 rounded-2xl p-6 md:p-8">
      <h2 ref={title} tabIndex={-1} className="text-h3 text-ink outline-none">
        {mode === "sent" ? s.sentTitle : mode === "password" ? s.passwordTitle : s.formTitle}
      </h2>
      {mode === "sent" ? (
        <>
          <Message tone="success" title={s.checkInbox} role="status">
            {s.sentText(email)}
          </Message>
          <p className="text-small text-muted">{s.sentHelp}</p>
          <LinkButton disabled={pending} onClick={send} className="self-start">
            {s.resend}
          </LinkButton>
          <LinkButton onClick={() => setMode("link")} className="self-start">
            {s.otherAddress}
          </LinkButton>
        </>
      ) : (
        <form
          className="flex flex-col gap-5"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())) return setError(t.errors.invalid_email ?? null);
            mode === "password" ? login() : send();
          }}
        >
          <Field
            label={s.email}
            type="email"
            name="email"
            autoComplete="email"
            inputMode="email"
            required
            placeholder={s.emailPlaceholder}
            help={mode === "link" ? s.emailHelp : undefined}
            error={mode === "link" ? error : null}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
          {mode === "password" && (
            <Field
              label={s.password}
              type="password"
              name="password"
              autoComplete="current-password"
              required
              error={error}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          )}
          <Button type="submit" disabled={pending} className="self-start">
            {mode === "password" ? s.submitPassword : s.sendLink}
          </Button>
          <LinkButton
            className="self-start"
            onClick={() => {
              setError(null);
              setMode(mode === "password" ? "link" : "password");
            }}
          >
            {mode === "password" ? s.useLink : s.usePassword}
          </LinkButton>
        </form>
      )}
      <p className="flex gap-2.5 border-t border-line pt-4 text-small text-muted">
        <Icon name="lock" className="text-ink" />
        {s.privacy}
      </p>
    </div>
  );
}
