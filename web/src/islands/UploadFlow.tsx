// Upload of a PDF: drop zone → selected file → upload, then the report page
// takes over (it shows the progress until the analysis is done).
import { useEffect, useId, useRef, useState, type DragEvent } from "react";
import { api, ApiError } from "../lib/api";
import { solveCaptcha } from "../lib/captcha";
import { path, type Lang } from "../i18n/routes";
import { param, useAction, useT } from "./hooks";
import { Button, ButtonLink, Icon, LinkButton, Message } from "./ui";

const MAX_BYTES = 5 * 1024 * 1024;

const size = (bytes: number, lang: Lang) =>
  new Intl.NumberFormat(lang === "fr" ? "fr-FR" : "en-GB", { style: "unit", unit: "kilobyte", unitDisplay: "short", maximumFractionDigits: 0 }).format(bytes / 1024);

export default function UploadFlow({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const input = useRef<HTMLInputElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [dragging, setDragging] = useState(false);
  const [projectName, setProjectName] = useState<string | null>(null);
  const [step, setStep] = useState<"captcha" | "upload" | null>(null);
  const [limited, setLimited] = useState(false);
  const [terms, setTerms] = useState(false);
  const [termsError, setTermsError] = useState(false);
  const termsId = useId();
  const { pending, error, setError, run } = useAction(t);
  const projectId = typeof window === "undefined" ? null : param("projet");

  useEffect(() => {
    if (!projectId) return;
    api.projects().then((r) => setProjectName(r.projects.find((p) => p.id === projectId)?.name ?? null), () => {});
  }, [projectId]);

  // Move the focus to the card's new heading when its state changes.
  useEffect(() => {
    if (file || error) heading.current?.focus();
  }, [file, error]);

  function pick(f: File | undefined) {
    if (!f) return;
    setFile(null);
    if (f.type !== "application/pdf" && !f.name.toLowerCase().endsWith(".pdf")) return setError(t.upload.onlyPdf);
    if (f.size > MAX_BYTES) return setError(t.errors.too_large ?? t.common.error);
    setError(null);
    setFile(f);
  }

  async function submit() {
    if (!file) return;
    if (!terms) {
      setTermsError(true);
      document.getElementById(termsId)?.focus();
      return;
    }
    const res = await run(async () => {
      try {
        setStep("captcha");
        const captcha = await solveCaptcha().catch(() => {
          throw new ApiError(403, "captcha", "");
        });
        setStep("upload");
        return await api.upload(file, captcha, projectId ?? undefined);
      } catch (e) {
        // Without an account, the daily limit leads to the account creation.
        if (e instanceof ApiError && e.code === "quota_scans" && document.documentElement.dataset.auth !== "user") setLimited(true);
        throw e;
      } finally {
        setStep(null);
      }
    });
    // A new version goes back to its project (its timeline shows the analysis
    // in progress); otherwise the report page shows the progress, then the report.
    if (res) {
      window.location.assign(
        projectId ? `${path("project", lang)}?id=${encodeURIComponent(projectId)}` : `${path("report", lang)}?id=${encodeURIComponent(res.id)}`,
      );
    } else setFile(null);
  }

  if (limited) {
    return (
      <div className="flex flex-col items-start gap-4 rounded-2xl border-2 border-brand bg-white px-6 py-7">
        <Message tone="info" title={t.anonLimit.title} role="alert">
          {t.anonLimit.text}
        </Message>
        <ButtonLink href={`${path("signIn", lang)}?next=${encodeURIComponent(path("analyze", lang))}`}>{t.anonLimit.cta}</ButtonLink>
      </div>
    );
  }

  function onDrop(e: DragEvent) {
    e.preventDefault();
    setDragging(false);
    pick(e.dataTransfer.files[0]);
  }

  const state = error ? "error" : file ? "ready" : "empty";
  const box =
    state === "error" ? "border-error bg-error-bg" : dragging ? "border-brand bg-info-bg" : "border-border bg-white";

  return (
    <div
      className={`flex flex-col items-center gap-4 rounded-2xl border-2 px-6 py-7 text-center transition-colors ${box}`}
      onDragOver={(e) => {
        e.preventDefault();
        setDragging(true);
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
    >
      <span className={`grid size-14 place-items-center rounded-lg ${state === "error" ? "bg-white text-error" : "bg-info-bg text-brand"}`}>
        <Icon name={state === "error" ? "warning" : state === "ready" ? "file" : "upload"} />
      </span>
      <h2 ref={heading} tabIndex={-1} className="text-h3 text-ink outline-none">
        {state === "error" ? t.upload.rejected : state === "ready" ? t.upload.ready : t.upload.drop}
      </h2>
      <p className={`text-body ${state === "error" ? "text-ink" : "text-muted"}`} role={state === "error" ? "alert" : undefined}>
        {state === "error" ? error : state === "ready" ? `${file!.name} · ${size(file!.size, lang)}` : t.upload.format}
      </p>
      {projectName && <p className="text-small text-muted">{t.upload.project(projectName)}</p>}

      <input ref={input} type="file" accept=".pdf" className="sr-only" tabIndex={-1} aria-hidden="true" onChange={(e) => pick(e.target.files?.[0])} />
      {state === "ready" ? (
        <>
          <div className="flex max-w-[32rem] flex-col gap-1.5 text-left">
            <div className="flex items-start gap-3">
              <input
                id={termsId}
                type="checkbox"
                className="mt-0.5 size-5 shrink-0 accent-brand"
                checked={terms}
                aria-invalid={termsError || undefined}
                aria-describedby={termsError ? `${termsId}-error` : undefined}
                onChange={(e) => {
                  setTerms(e.target.checked);
                  setTermsError(false);
                }}
              />
              <label htmlFor={termsId} className="text-small text-ink">
                {t.upload.terms}{" "}
                <a className="text-small text-brand underline" href={path("terms", lang)} target="_blank" rel="noopener">
                  {t.upload.termsLink}
                </a>
              </label>
            </div>
            {termsError && (
              <p id={`${termsId}-error`} className="flex items-center gap-2 text-small text-error" role="alert">
                <Icon name="warning" size={20} />
                {t.upload.termsRequired}
              </p>
            )}
          </div>
          <Button onClick={submit} disabled={pending} aria-busy={pending}>
            {step === "captcha" ? t.captcha.checking : pending ? t.upload.sending : t.upload.run}
          </Button>
          <LinkButton onClick={() => input.current?.click()} disabled={pending}>
            {t.upload.change}
          </LinkButton>
        </>
      ) : (
        <Button onClick={() => input.current?.click()}>{state === "error" ? t.upload.chooseOther : t.upload.choose}</Button>
      )}
    </div>
  );
}
