// "Projets": the list of projects and the creation form.
import { useState } from "react";
import { api, ApiError, type Project } from "../lib/api";
import { path, type Lang } from "../i18n/routes";
import { useAction, useLoad, useT } from "./hooks";
import { Gate } from "./Gate";
import { Button, Field, Intro } from "./ui";

export default function Projects({ lang }: { lang: Lang }) {
  const t = useT(lang);
  const p = t.projects;
  const [load, reload] = useLoad(async () => {
    const me = await api.me();
    if (!me.user) throw new ApiError(401, "unauthenticated", "");
    return (await api.projects()).projects;
  }, []);
  const [name, setName] = useState("");
  const { pending, error, run } = useAction(t);

  return (
    <>
      <Intro eyebrow={p.eyebrow} title={p.title} lead={p.lead} />
      <Gate load={load} t={t} lang={lang} onRetry={reload}>
        {(projects: Project[]) => (
          <div className="grid items-start gap-6 lg:grid-cols-[1.6fr_1fr]">
            {projects.length === 0 ? (
              <p className="card p-6 text-body text-muted">{p.empty}</p>
            ) : (
              <ul className="flex flex-col gap-3">
                {projects.map((pr) => (
                  <li key={pr.id} className="card flex flex-col gap-3 px-6 py-5 sm:flex-row sm:items-center">
                    <div className="flex-1">
                      <h2 className="text-proof text-ink">{pr.name}</h2>
                      <p className="text-small text-muted">
                        {p.versions(pr.versions)} · {t.common.date(pr.created_at)}
                      </p>
                    </div>
                    <a className="link" href={`${path("project", lang)}?id=${encodeURIComponent(pr.id)}`}>
                      {p.open}
                      <span className="sr-only"> · {pr.name}</span>
                    </a>
                  </li>
                ))}
              </ul>
            )}
            <form
              className="card flex flex-col gap-4 p-6"
              onSubmit={async (e) => {
                e.preventDefault();
                const created = await run(() => api.createProject(name.trim()));
                if (created) window.location.assign(`${path("project", lang)}?id=${encodeURIComponent(created.id)}`);
              }}
            >
              <Field label={p.createLabel} placeholder={p.createPlaceholder} maxLength={80} required value={name} error={error} onChange={(e) => setName(e.target.value)} />
              <Button type="submit" disabled={pending || !name.trim()} className="self-start">
                {p.create}
              </Button>
            </form>
          </div>
        )}
      </Gate>
    </>
  );
}
