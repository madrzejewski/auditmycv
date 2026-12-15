// Shared states of the islands: loading, error, signed-out.
import type { ReactNode } from "react";
import { ApiError } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import { errorText, type Load } from "./hooks";
import type { AppDict } from "../i18n/app";
import { ButtonLink, LinkButton, Live, Message } from "./ui";

export function Gate<T>({ load, t, lang, onRetry, children }: { load: Load<T>; t: AppDict; lang: Lang; onRetry?: () => void; children: (data: T) => ReactNode }) {
  if (load.state === "loading") return <div className="py-9"><Live>{t.common.loading}</Live></div>;
  if (load.state === "error") {
    if (load.error instanceof ApiError && load.error.status === 401) return <SignedOut t={t} lang={lang} />;
    return (
      <div className="flex flex-col items-start gap-4 py-9">
        <Message tone="error" title={errorText(t, load.error)} role="alert" />
        {onRetry && <LinkButton onClick={onRetry}>{t.common.retry}</LinkButton>}
      </div>
    );
  }
  return <>{children(load.data)}</>;
}

export function SignedOut({ t, lang }: { t: AppDict; lang: Lang }) {
  return (
    <div className="flex flex-col items-start gap-4 py-9">
      <Message tone="info" title={t.common.signInRequired} />
      <ButtonLink href={`${path("signIn", lang)}?next=${encodeURIComponent(location.pathname + location.search)}`}>{t.common.signIn}</ButtonLink>
    </div>
  );
}
