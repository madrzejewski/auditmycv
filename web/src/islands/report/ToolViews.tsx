// "The CV as each tool sees it": our candidate profile first (the most useful
// view, open by default), then one tab per extractor (raw text), OpenResume's
// parser and the regex rules of a classic ATS. Accessible tabs (WAI-ARIA
// pattern): arrow keys, Home/End, roving tabindex, panels labelled by their tab.
import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import type { AppDict } from "../../i18n/app";
import type { OpenResume, Profile, ProfileEntry, Scan } from "../../lib/api";
import { Chip } from "../ui";

const TEXT_ORDER = ["pdftotext", "pdftotext-layout", "pdfminer.six", "pypdf", "tika"];

type Tab = { id: string; label: string; help: string; panel: () => ReactNode };

export function ToolViews({ scan, t }: { scan: Scan; t: AppDict }) {
  const v = t.views;
  const texts = scan.texts && Object.keys(scan.texts).length > 0 ? scan.texts : scan.text ? { pdftotext: scan.text } : {};
  const names = [...TEXT_ORDER.filter((n) => n in texts), ...Object.keys(texts).filter((n) => !TEXT_ORDER.includes(n))];
  const tabs: Tab[] = [];
  if (scan.profile) tabs.push({ id: "profile", label: v.profile, help: v.profileHelp, panel: () => <ProfileView p={scan.profile!} t={t} /> });
  for (const n of names)
    tabs.push({
      id: `text-${n}`,
      label: v.texts[n] ?? n,
      help: v.textHelp[n] ?? "",
      panel: () => <RawText text={texts[n] ?? ""} empty={v.empty} />,
    });
  if (scan.openresume) tabs.push({ id: "openresume", label: v.openresume, help: v.openresumeHelp, panel: () => <OpenResumeView o={scan.openresume!} t={t} /> });
  if (scan.ats) tabs.push({ id: "regex", label: v.regex, help: v.regexHelp, panel: () => <RegexView scan={scan} t={t} /> });

  const [active, setActive] = useState(0);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const base = useId();
  if (tabs.length === 0) return null;

  function onKey(e: KeyboardEvent) {
    const last = tabs.length - 1;
    const next = { ArrowRight: active === last ? 0 : active + 1, ArrowLeft: active === 0 ? last : active - 1, Home: 0, End: last }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    setActive(next);
    refs.current[next]?.focus();
  }

  const tab = tabs[active]!;
  return (
    <section className="flex flex-col gap-3.5 py-5.5" aria-labelledby={`${base}-title`}>
      <div>
        <h2 id={`${base}-title`} className="text-h3 text-ink md:text-h2">
          {v.title}
        </h2>
        <p className="mt-1 max-w-[52rem] text-body text-muted">{v.lead}</p>
      </div>
      <div role="tablist" aria-label={v.tabs} className="-mx-1 flex gap-1 overflow-x-auto border-b border-line px-1" onKeyDown={onKey}>
        {tabs.map((tb, i) => (
          <button
            key={tb.id}
            ref={(el) => {
              refs.current[i] = el;
            }}
            id={`${base}-tab-${tb.id}`}
            role="tab"
            type="button"
            aria-selected={i === active}
            aria-controls={`${base}-panel-${tb.id}`}
            tabIndex={i === active ? 0 : -1}
            onClick={() => setActive(i)}
            className={`-mb-px shrink-0 rounded-t-lg border-b-2 px-3.5 py-2.5 text-label whitespace-nowrap transition-colors ${
              i === active ? "border-brand text-brand" : "border-transparent text-muted hover:text-ink"
            }`}
          >
            {tb.label}
          </button>
        ))}
      </div>
      <div id={`${base}-panel-${tab.id}`} role="tabpanel" aria-labelledby={`${base}-tab-${tab.id}`} tabIndex={0} className="flex flex-col gap-3 rounded-md">
        {tab.help && <p className="text-small text-muted">{tab.help}</p>}
        {tab.panel()}
      </div>
    </section>
  );
}

function RawText({ text, empty }: { text: string; empty: string }) {
  if (!text.trim()) return <p className="text-body text-muted">{empty}</p>;
  return <pre className="max-h-[32rem] overflow-auto rounded-xl bg-ink p-5 font-sans text-body leading-snug whitespace-pre-wrap text-white">{text}</pre>;
}

function Fields({ rows, missing }: { rows: [string, ReactNode][]; missing: string }) {
  return (
    <dl className="grid grid-cols-[minmax(7rem,auto)_1fr] gap-x-6 gap-y-2">
      {rows.map(([k, val]) => (
        <div key={k} className="contents">
          <dt className="text-label text-ink">{k}</dt>
          <dd className={val ? "text-body break-words text-ink" : "text-body text-muted"}>{val || missing}</dd>
        </div>
      ))}
    </dl>
  );
}

function Entries({ title, items }: { title: string; items: ProfileEntry[] | null }) {
  if (!items || items.length === 0) return null;
  return (
    <div>
      <h3 className="text-label text-ink">{title}</h3>
      <ul className="mt-2 flex flex-col gap-1.5">
        {items.slice(0, 10).map((e, i) => (
          <li key={i} className="text-body text-ink">
            {[e.title, e.organization].filter(Boolean).join(" · ") || "—"}
            {e.dates ? <span className="text-muted"> · {e.dates}</span> : <span className="text-warning"> · ?</span>}
          </li>
        ))}
      </ul>
    </div>
  );
}

function Skills({ title, items }: { title: string; items: string[] | null }) {
  if (!items || items.length === 0) return null;
  return (
    <div>
      <h3 className="text-label text-ink">{title}</h3>
      <ul className="mt-2 flex flex-wrap gap-2">
        {items.slice(0, 30).map((s) => (
          <Chip key={s} tone="neutral">
            {s}
          </Chip>
        ))}
      </ul>
    </div>
  );
}

function ProfileView({ p, t }: { p: Profile; t: AppDict }) {
  const f = t.report.profileFields;
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <div className="card p-5">
        <Fields
          missing={t.report.missing}
          rows={[
            [f.name, p.fields.name],
            [f.headline, p.fields.headline],
            [f.email, p.fields.email],
            [f.phone, p.fields.phone],
            [f.location, p.fields.location],
          ]}
        />
      </div>
      <div className="card flex flex-col gap-4 p-5">
        <Entries title={t.report.experience} items={p.experience} />
        <Entries title={t.views.fields.degrees} items={p.education} />
        <Skills title={t.report.skills} items={p.skills} />
      </div>
    </div>
  );
}

function OpenResumeView({ o, t }: { o: OpenResume; t: AppDict }) {
  const f = t.report.profileFields;
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <div className="card p-5">
        <Fields
          missing={t.report.missing}
          rows={[
            [f.name, o.fields.name],
            [f.email, o.fields.email],
            [f.phone, o.fields.phone],
            [f.location, o.fields.location],
            ["URL", o.fields.url],
            [t.views.fields.summary, o.fields.summary],
          ]}
        />
      </div>
      <div className="card flex flex-col gap-4 p-5">
        <Entries title={t.report.experience} items={o.experience} />
        <Entries title={t.views.fields.degrees} items={o.education} />
        <Skills title={t.report.skills} items={o.skills} />
      </div>
    </div>
  );
}

function RegexView({ scan, t }: { scan: Scan; t: AppDict }) {
  const a = scan.ats!;
  const v = t.views;
  const join = (xs: string[] | null | undefined) => (xs && xs.length ? xs.join(" · ") : "");
  const name = (x: string) => (x ? (v.names[x] ?? x) : x);
  const ranges = (a.date_ranges ?? []).map((r) => `${r.raw} → ${r.start} … ${r.current ? v.now : r.end}`);
  return (
    <div className="card p-5">
      <Fields
        missing={v.none}
        rows={[
          [v.fields.emails, join(a.emails)],
          [v.fields.phones, join(a.phones)],
          [v.fields.linkedin, join(a.links.linkedin)],
          [v.fields.github, join(a.links.github)],
          [v.fields.links, join(a.links.other)],
          [v.fields.locations, join(a.locations)],
          [
            v.fields.ranges,
            ranges.length ? (
              <ul className="flex flex-col gap-0.5">
                {ranges.map((r) => (
                  <li key={r}>{r}</li>
                ))}
              </ul>
            ) : (
              ""
            ),
          ],
          [v.fields.experience, a.experience_months ? v.years(a.experience_months) : ""],
          [v.fields.degree, name(a.highest_degree)],
          [v.fields.languages, (a.languages ?? []).map((l) => (l.level ? `${name(l.name)} (${l.level})` : name(l.name))).join(" · ")],
          [v.fields.licence, a.driving_licence ? v.yes : v.no],
          [v.fields.personal, join((a.personal_data ?? []).map((k) => v.personal[k] ?? k))],
        ]}
      />
    </div>
  );
}
