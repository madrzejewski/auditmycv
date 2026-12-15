// "Lecture du PDF en cours": the steps of the analysis and their state. In
// SaaS mode (antivirus required), ClamAV scans the file before any parser.
import { useEffect, useState } from "react";
import type { AppDict } from "../../i18n/app";
import { path, type Lang } from "../../i18n/routes";
import { api, type Scan } from "../../lib/api";
import { Intro, Status } from "../ui";

type State = "queued" | "next" | "running" | "done";

export function Processing({ scan, t, lang }: { scan: Scan; t: AppDict; lang: Lang }) {
  const p = t.processing;
  const [antivirus, setAntivirus] = useState(false);
  useEffect(() => {
    api.config().then((c) => setAntivirus(!!c.features.antivirus), () => {});
  }, []);
  const steps = antivirus ? p.steps.flatMap((s, i) => (i === 0 ? [s, p.antivirusStep] : [s])) : p.steps;
  // queued: nothing started; running: the file opened (and scanned: it takes
  // a fraction of a second), extraction under way.
  const states: State[] = steps.map((_, i) => {
    if (scan.status === "queued") return i === 0 ? "queued" : "next";
    const extraction = antivirus ? 2 : 1;
    return i < extraction ? "done" : i === extraction ? "running" : "next";
  });
  return (
    <>
      <Intro eyebrow={p.eyebrow} title={p.title} lead={p.lead} />
      <section className="card" aria-labelledby="processing-file" aria-busy="true">
        <h2 id="processing-file" className="border-b border-line px-5 py-5 text-proof text-ink">
          {scan.filename}
          {scan.pages ? ` · ${t.common.pages(scan.pages)}` : ""}
        </h2>
        <ol className="divide-y divide-line px-5">
          {steps.map((s, i) => (
            <li key={s.title} className="flex flex-col gap-3 py-5 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <p className="text-proof text-ink">{s.title}</p>
                <p className="mt-1 text-body text-muted">{s.text}</p>
              </div>
              {states[i] === "done" ? (
                <Status tone="success">{p.done}</Status>
              ) : (
                <Status tone="info">{states[i] === "running" ? p.running : states[i] === "queued" ? p.queued : p.next}</Status>
              )}
            </li>
          ))}
        </ol>
      </section>
      <p className="sr-only" role="status">
        {p.title}
      </p>
      <a className="link mt-6 inline-block" href={path("sample", lang)}>
        {p.seeExample}
      </a>
    </>
  );
}
