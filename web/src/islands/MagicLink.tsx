// A link opened outside the requesting browser needs an explicit account choice.
import { useEffect, useRef, useState } from "react";
import { api } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import { errorText, param, useT } from "./hooks";
import { Button, ButtonLink, Intro, Live, Message } from "./ui";

export default function MagicLink({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const [link] = useState(() => ({ token: param("token"), kind: param("kind") === "verify" ? "verify" : "magic" }));
  const [email, setEmail] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const started = useRef(false);

  async function verify(confirmEmail?: string) {
    if (!link.token) return setError(t.errors.invalid_token ?? t.common.error);
    setPending(true);
    try {
      const result = await api.magicVerify(link.token, link.kind, confirmEmail);
      if (result.status === "confirm_email") {
        setEmail(result.email);
      } else {
        await api.me();
        window.location.replace(path("reports", lang));
      }
    } catch (e) {
      setError(errorText(t, e));
    } finally {
      setPending(false);
    }
  }

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    window.history.replaceState(window.history.state, "", window.location.pathname);
    void verify();
  }, []);

  if (error) return (
    <Intro eyebrow={t.signIn.sentTitle} title={t.signIn.linkFailed}>
      <div className="flex flex-col items-start gap-6 pt-4">
        <Message tone="error" title={error} role="alert" />
        <ButtonLink href={path("signIn", lang)}>{t.signIn.newLink}</ButtonLink>
      </div>
    </Intro>
  );
  if (email) return (
    <Intro eyebrow={t.common.signIn} title={t.signIn.confirmAccount}>
      <div className="flex flex-col items-start gap-4 pt-4">
        <Button disabled={pending} onClick={() => verify(email)}>{t.signIn.continueAs(email)}</Button>
        <a className="link" href={path("signIn", lang)}>{t.signIn.otherAddress}</a>
      </div>
    </Intro>
  );
  return <div className="py-9"><Live>{t.signIn.verifying}</Live></div>;
}
