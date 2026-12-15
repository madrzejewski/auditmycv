// A thin client for the Go API. Same origin (Caddy routes /api to it), session
// cookie, JSON in and out. Errors come back as RFC 9457 problem details with a
// stable `code`, translated by the islands (i18n/app.ts, errors).

export interface AppConfig {
  limits: { max_upload_bytes: number; max_pages: number; max_chars: number; max_job_chars: number; retention_days: number };
  features: { ai: boolean; antivirus?: boolean };
}

export interface User {
  id: string;
  email: string;
  verified: boolean;
  has_password: boolean;
  admin: boolean;
}

export interface Me {
  user: User | null;
  /** Daily limits of the viewer: scan, ai, share. */
  limits: Record<string, number>;
  usage: Record<string, number>;
  unlimited: boolean;
  /** Email of the admin acting as this account ("log in as"). */
  impersonator?: string;
  can_import?: boolean;
}

export interface Finding {
  id: string;
  level: "ok" | "info" | "warn" | "fail";
  title: string;
  detail: string;
  samples: string[] | null;
  code?: string;
  params?: Record<string, string>;
  kind?: "advice";
}

export interface ProfileEntry {
  title: string;
  organization: string;
  dates: string;
}

export interface Profile {
  fields: { name: string; headline: string; email: string; phone: string; location: string; links: string[] | null };
  sections: { role: string; title: string }[] | null;
  experience: ProfileEntry[] | null;
  education: ProfileEntry[] | null;
  skills: string[] | null;
  languages: string[] | null;
  completeness: number;
  detached_dates: string[] | null;
}

export interface OpenResume {
  fields: { name: string; email: string; phone: string; location: string; url: string; summary: string };
  experience: ProfileEntry[] | null;
  education: ProfileEntry[] | null;
  skills: string[] | null;
}

export interface CVAnalysis {
  headline: string;
  summary: string;
  seniority: string;
  years_experience: number;
  hard_skills: string[];
  soft_skills: string[];
  languages: string[];
  keywords: string[];
  strengths: string[];
  improvements: string[] | null;
  injection_detected: boolean;
  injection_note: string;
  input_truncated: boolean;
  suspect_samples?: string[];
}

export interface JobAnalysis {
  title: string;
  company: string;
  location: string;
  contract: string;
  seniority: string;
  summary: string;
  must_have: string[];
  nice_to_have: string[];
  keywords: string[];
  soft_skills: string[];
  languages: string[];
  injection_detected: boolean;
  input_truncated: boolean;
}

export interface Match {
  score: number;
  keyword_score: number;
  ai_score: number | null;
  must_found: string[];
  must_missing: string[];
  nice_found: string[];
  nice_missing: string[];
  keywords_found: string[];
  keywords_missing: string[];
  ai: {
    score: number;
    verdict: string;
    matched: string[];
    partial: string[];
    missing: string[];
    strengths: string[];
    gaps: string[];
    advice: string[] | null;
    injection_detected: boolean;
  } | null;
}

export interface Scan {
  id: string;
  status: "queued" | "running" | "done" | "failed";
  error_code?: string;
  filename: string;
  created_at: string;
  expires_at: string | null;
  keep: boolean;
  share_url: string | null;
  /** The viewer may change the report; otherwise read-only, through its link. */
  owner: boolean;
  /** Another version of the report's project is shared: it does not expire. */
  project_shared: boolean;
  /** The report belongs to an account: AI, job ads, keeping and sharing are for accounts. */
  account: boolean;
  pages?: number;
  score?: number;
  verdict?: "ok" | "warn" | "fail";
  counts?: Record<"ok" | "info" | "warn" | "fail", number>;
  findings?: Finding[];
  texts?: Record<string, string>;
  ats?: AtsFields;
  skills?: SkillView[];
  family?: FamilyView;
  job_skills?: StoredSkill[];
  job_family?: string;
  properties?: Record<string, string>;
  fonts?: { name: string; type: string; embedded: boolean; unicode: boolean }[];
  extractors?: { name: string; chars: number; error?: string }[];
  contact?: { email: boolean; phone: boolean };
  text?: string;
  truncated?: boolean;
  keywords?: string[];
  profile?: Profile;
  openresume?: OpenResume;
  ai_status: Record<string, string>;
  ai_cv?: CVAnalysis;
  job_text?: string;
  ai_job?: JobAnalysis;
  match?: Match;
  engine_version: string | null;
  engine?: { version: string; tools: Record<string, string> };
  /** SaaS: the antivirus scan the PDF went through before analysis. */
  antivirus?: { engine: string; signatures: string; ms: number };
  project_id: string | null;
  version_label: string | null;
  can_refresh: boolean;
  current_engine?: string;
  runs?: Run[];
}

export interface Run {
  id: string;
  engine_version: string;
  status: "queued" | "running" | "done" | "failed";
  attempts: number;
  error_code: string | null;
  score: number | null;
  image_digest: string | null;
  duration_ms: number | null;
  created_at: string;
  finished_at: string | null;
}

export interface Project {
  id: string;
  name: string;
  created_at: string;
  versions: number;
  best_score: number | null;
  last_score: number | null;
}

/** What changed from the previous version: problems fixed and new ones. */
export interface Diff {
  resolved: Finding[] | null;
  introduced: Finding[] | null;
}

export interface TimelineEntry {
  scan_id: string;
  label: string;
  filename: string;
  created_at: string;
  status: Scan["status"];
  engine_version: string | null;
  score: number | null;
  counts?: Record<"ok" | "warn" | "fail", number>;
  completeness?: number;
  match_score?: number;
  diff?: Diff;
  expires_at: string | null;
}

export interface Timeline {
  project: Project;
  entries: TimelineEntry[];
  current_engine: string;
  mixed_engines: boolean;
}

export interface ScanListItem {
  id: string;
  status: Scan["status"];
  filename: string;
  score: number | null;
  pages: number | null;
  keep: boolean;
  shared: boolean;
  has_match: boolean;
  created_at: string;
  expires_at: string | null;
}


export interface AtsFields {
  emails: string[] | null;
  phones: string[] | null;
  links: { linkedin: string[] | null; github: string[] | null; other: string[] | null };
  locations: string[] | null;
  date_ranges: { raw: string; start: string; end: string; current: boolean }[] | null;
  experience_months: number;
  degrees: { label: string; level: number | null }[] | null;
  highest_degree: string;
  languages: { name: string; level: string }[] | null;
  driving_licence: boolean;
  personal_data: string[] | null;
}

export interface StoredSkill {
  id: string;
  name: string;
  kind: string;
  count: number;
}

export interface SkillView extends StoredSkill {
  family_docs: number;
  overall_docs: number;
}

export interface FamilyView {
  detected: string;
  chosen?: string;
  scores: { family: string; score: number }[] | null;
  docs: number;
  total: number;
  options: string[];
}

export interface Stats {
  source: "cv" | "job";
  family: string;
  docs: number;
  total: number;
  families: { family: string; docs: number }[];
  keywords: { id: string; name: string; kind: string; docs: number; occurrences: number }[];
}

// --- admin ---------------------------------------------------------------------

export interface AdminOverview {
  queued: number;
  running: number;
  stuck: number;
  oldest_queued: string | null;
  runs_24h: Record<string, number>;
  errors_24h: Record<string, number>;
  runners_alive: number;
  runners_total: number;
  users: number;
  users_today: number;
  scans: number;
  scans_today: number;
  anon_scans: number;
  shared: number;
  pending_purge: number;
  audit_today: number;
  engine: string | null;
  pending_jobs: number;
  failed_jobs_24h: number;
}

export interface AdminRun {
  id: string;
  scan_id: string;
  engine_version: string;
  status: "queued" | "running" | "done" | "failed";
  attempts: number;
  error_code: string | null;
  score: number | null;
  duration_ms: number | null;
  created_at: string;
  finished_at: string | null;
  filename: string;
  user_id: string | null;
  user_email: string | null;
  runner_name: string | null;
  lease_until: string | null;
  scan_status: string;
}

export interface AdminRunner {
  id: string;
  name: string;
  labels: Record<string, string>;
  capabilities: { version: string; image: string; digest?: string }[] | null;
  enabled: boolean;
  created_at: string;
  last_seen_at: string | null;
  last_ip: string | null;
  running: number;
  done_24h: number;
  failed_24h: number;
  done_7d: number;
  failed_7d: number;
  avg_ms: number | null;
  p95_ms: number | null;
  last_run_at: string | null;
  alive: boolean;
}

export interface AdminUser {
  id: string;
  email: string;
  verified: boolean;
  admin: boolean;
  has_password: boolean;
  created_at: string;
  scans: number;
  projects: number;
  shared: number;
  last_login_at: string | null;
  last_ip: string | null;
}

export interface AdminScan {
  id: string;
  filename: string;
  status: string;
  error_code: string | null;
  score: number | null;
  project_id: string | null;
  shared: boolean;
  keep: boolean;
  created_at: string;
  expires_at: string | null;
}

export interface AuditEntry {
  id: number;
  created_at: string;
  action: string;
  actor_id: string | null;
  actor_email: string | null;
  user_id: string | null;
  target: string | null;
  ip: string | null;
  user_agent: string | null;
  details: Record<string, unknown>;
}

export interface BackgroundJob {
  id: number;
  kind: string;
  state: string;
  attempt: number;
  max_attempts: number;
  created_at: string;
  scheduled_at: string;
  finalized_at: string | null;
  errors: { at: string; error: string; attempt: number }[];
}

export interface PurgeReport {
  requeued_runs: number;
  failed_runs: number;
  orphan_scans: number;
  purged_scans: number;
  orphan_files: number;
}

const enc = encodeURIComponent;

export const admin = {
  overview: () => request<AdminOverview>("GET", "/api/admin/overview"),
  runs: (state: string, scan = "") => request<{ runs: AdminRun[] }>("GET", `/api/admin/runs?${new URLSearchParams({ state, scan })}`),
  run: (id: string) => request<{ run: AdminRun; report: unknown; pdf_present: boolean }>("GET", `/api/admin/runs/${enc(id)}`),
  requeue: (id: string) => request<void>("POST", `/api/admin/runs/${enc(id)}/requeue`),
  cancel: (id: string) => request<void>("POST", `/api/admin/runs/${enc(id)}/cancel`),
  jobs: (state: string) => request<{ jobs: BackgroundJob[] }>("GET", `/api/admin/jobs?state=${enc(state)}`),
  runners: () => request<{ runners: AdminRunner[] }>("GET", "/api/admin/runners"),
  setRunner: (id: string, enabled: boolean) => request<void>("PUT", `/api/admin/runners/${enc(id)}`, { enabled }),
  users: (q: string) => request<{ users: AdminUser[] }>("GET", `/api/admin/users?q=${enc(q)}`),
  user: (id: string) => request<{ user: AdminUser; scans: AdminScan[]; audit: AuditEntry[] }>("GET", `/api/admin/users/${enc(id)}`),
  setEmail: (id: string, email: string) => request<void>("PATCH", `/api/admin/users/${enc(id)}`, { email }),
  setPassword: (id: string, password: string) => request<void>("POST", `/api/admin/users/${enc(id)}/password`, { password }),
  sendReset: (id: string) => request<void>("POST", `/api/admin/users/${enc(id)}/reset`),
  revoke: (id: string) => request<void>("POST", `/api/admin/users/${enc(id)}/revoke`),
  exportURL: (id: string) => `/api/admin/users/${enc(id)}/export`,
  deleteUser: (id: string, confirm: string) => request<void>("DELETE", `/api/admin/users/${enc(id)}`, { confirm }),
  impersonate: (id: string) => request<void>("POST", `/api/admin/users/${enc(id)}/impersonate`),
  stopImpersonating: () => request<void>("POST", "/api/admin/impersonate/stop"),
  audit: (f: { user?: string; ip?: string; action?: string; target?: string; before?: number }) =>
    request<{ entries: AuditEntry[] }>(
      "GET",
      `/api/admin/audit?${new URLSearchParams(Object.entries(f).filter(([, v]) => v !== undefined && v !== "").map(([k, v]) => [k, String(v)]))}`,
    ),
  purge: () => request<PurgeReport>("POST", "/api/admin/purge"),
};

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
  const init: RequestInit = { method, credentials: "same-origin", headers: { Accept: "application/json", ...headers } };
  if (body instanceof FormData) {
    init.body = body;
  } else if (body !== undefined) {
    init.body = JSON.stringify(body);
    (init.headers as Record<string, string>)["Content-Type"] = "application/json";
  }
  // The page's language: the API writes emails, AI text and share pages in it.
  const lang = document.documentElement.lang.startsWith("en") ? "en" : "fr";
  const res = await fetch(`${path}${path.includes("?") ? "&" : "?"}lang=${lang}`, init);
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    if (res.status === 401) setSignedIn(false);
    throw new ApiError(res.status, data.code ?? "error", data.title ?? "error");
  }
  return data as T;
}

export const api = {
  config: () => request<AppConfig>("GET", "/api/config"),
  me: async () => {
    const me = await request<Me>("GET", "/api/me");
    setSignedIn(me.user !== null);
    return me;
  },

  // Sign-in and anonymous uploads carry a solved captcha (lib/captcha.ts).
  login: (email: string, password: string, captcha: string) =>
    request<{ status: string }>("POST", "/api/auth/login", { email, password }, { "X-Captcha": captcha }),
  magicRequest: (email: string, captcha: string) =>
    request<{ status: string }>("POST", "/api/auth/magic/request", { email }, { "X-Captcha": captcha }),
  magicVerify: (token: string, kind: string, confirm_email?: string) =>
    request<{ status: "confirm_email"; email: string } | { status: "logged_in" }>("POST", "/api/auth/magic/verify", { token, kind, confirm_email }),
  importScans: (confirm_email: string) => request<{ imported: number }>("POST", "/api/me/scans/import", { confirm_email }),
  logout: async () => {
    await request<void>("POST", "/api/auth/logout");
    setSignedIn(false);
  },
  setPassword: (password: string) => request<void>("POST", "/api/auth/password", { password }),
  resendVerify: () => request<void>("POST", "/api/auth/verify/resend"),

  upload: (file: File, captcha: string, projectId?: string) => {
    const form = new FormData();
    if (projectId) form.append("project_id", projectId);
    form.append("terms", "accepted"); // checked by the user in the upload form
    form.append("file", file);
    return request<{ id: string }>("POST", "/api/scans", form, { "X-Captcha": captcha });
  },
  setFamily: (id: string, family: string) => request<void>("PUT", `/api/scans/${encodeURIComponent(id)}/family`, { family }),
  stats: (source: "cv" | "job", family: string, kind: string, limit = 30) =>
    request<Stats>("GET", `/api/stats?${new URLSearchParams({ source, family, kind, limit: String(limit) })}`),
  scan: (id: string) => request<Scan>("GET", `/api/scans/${encodeURIComponent(id)}`),
  scans: () => request<{ scans: ScanListItem[] }>("GET", "/api/scans"),
  deleteScan: (id: string) => request<void>("DELETE", `/api/scans/${encodeURIComponent(id)}`),
  analyzeCV: (id: string) => request<{ status: string }>("POST", `/api/scans/${encodeURIComponent(id)}/ai/cv`),
  setJob: (id: string, text: string) => request<{ status: string }>("PUT", `/api/scans/${encodeURIComponent(id)}/job`, { text }),
  keep: (id: string, keep: boolean) => request<void>("PUT", `/api/scans/${encodeURIComponent(id)}/keep`, { keep }),
  share: (id: string) => request<{ share_url: string }>("POST", `/api/scans/${encodeURIComponent(id)}/share`),
  unshare: (id: string) => request<void>("DELETE", `/api/scans/${encodeURIComponent(id)}/share`),

  refresh: (id: string) => request<{ status: string }>("POST", `/api/scans/${encodeURIComponent(id)}/refresh`),
  projects: () => request<{ projects: Project[] }>("GET", "/api/projects"),
  createProject: (name: string) => request<Project>("POST", "/api/projects", { name }),
  timeline: (id: string) => request<Timeline>("GET", `/api/projects/${encodeURIComponent(id)}/timeline`),
  refreshProject: (id: string) =>
    request<{ queued: number; skipped: Record<string, number> }>("POST", `/api/projects/${encodeURIComponent(id)}/refresh`),

  deleteAllScans: () => request<{ deleted: number }>("DELETE", "/api/me/scans"),
  deleteAccount: (confirm: string) => request<void>("DELETE", "/api/me", { confirm }),

};

export const exportURL = "/api/me/export";

/**
 * Remembers whether the visitor is signed in, for the static pages' inline
 * script (Base.astro) that picks the navigation before first paint. Only a
 * display hint: every authorisation decision stays on the server.
 */
export function setSignedIn(on: boolean) {
  try {
    if (on) localStorage.setItem("amc:auth", "1");
    else localStorage.removeItem("amc:auth");
    document.documentElement.dataset.auth = on ? "user" : "";
  } catch {
    /* storage blocked: the navigation stays the visitor's one */
  }
}
