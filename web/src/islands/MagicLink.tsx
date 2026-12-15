// Landing page of the emailed link: verifies the token, then goes on.
import { useEffect, useState } from "react";
import { api } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import { errorText, param, useT } from "./hooks";
import { ButtonLink, Intro, Live, Message } from "./ui";

export default function MagicLink({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const token = param("token");
    const kind = param("kind") === "verify" ? "verify" : "magic";
    if (!token) return setError(t.errors.invalid_token ?? t.common.error);
    api
      .magicVerify(token, kind)
      .then(() => api.me())
      .then(() => window.location.replace(path("reports", lang)))
      .catch((e) => setError(errorText(t, e)));
  }, [lang, t]);

  return error ? (
    <Intro eyebrow={t.signIn.sentTitle} title={t.signIn.linkFailed}>
      <div className="flex flex-col items-start gap-6 pt-4">
        <Message tone="error" title={error} role="alert" />
        <ButtonLink href={path("signIn", lang)}>{t.signIn.newLink}</ButtonLink>
      </div>
    </Intro>
  ) : (
    <div className="py-9">
      <Live>{t.signIn.verifying}</Live>
    </div>
  );
}
