-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email              citext NOT NULL UNIQUE,
    password_hash      text,
    email_verified_at  timestamptz,
    is_admin           boolean NOT NULL DEFAULT false, -- no daily limits, access to /admin
    created_at         timestamptz NOT NULL DEFAULT now(),
    sessions_revoked_at timestamptz -- sessions opened before are refused ("log out everywhere")
);

-- Server-side sessions (alexedwards/scs pgxstore layout).
CREATE TABLE sessions (
    token  text PRIMARY KEY,
    data   bytea NOT NULL,
    expiry timestamptz NOT NULL
);
CREATE INDEX sessions_expiry_idx ON sessions (expiry);

-- One-time tokens: magic links and email verification. Only the SHA-256 of
-- the token is stored, so a database leak does not give working links.
CREATE TABLE login_tokens (
    token_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    text NOT NULL CHECK (purpose IN ('magic', 'verify')),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX login_tokens_expires_idx ON login_tokens (expires_at);

-- Analysis engine versions: one row per published analyzer image. A report
-- always says which engine produced it, and what that engine was made of.
CREATE TABLE engine_versions (
    version      text PRIMARY KEY,                -- semver of the analysis logic, e.g. 2.0.0
    image        text NOT NULL,                   -- registry/atscan-analyzer:2.0.0
    digest       text,                            -- sha256:..., filled by the first runner that runs it
    tools        jsonb NOT NULL DEFAULT '{}'::jsonb, -- {"pdftotext":"25.03.0","tika":"3.4.0",...}
    changelog    text NOT NULL DEFAULT '',
    published_at timestamptz NOT NULL DEFAULT now(),
    retired_at   timestamptz                      -- no new runs with it
);

-- Runners: machines that pull analysis jobs (one per VM). Only the SHA-256
-- of the token is stored.
CREATE TABLE runners (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    labels       jsonb NOT NULL DEFAULT '{}'::jsonb,
    capabilities jsonb NOT NULL DEFAULT '[]'::jsonb, -- engine versions it can run, from its last poll
    enabled      boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,
    last_ip      text
);

-- Projects: a CV's successive versions, to follow what improved.
CREATE TABLE projects (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX projects_user_idx ON projects (user_id, created_at DESC);

-- One scan = one uploaded CV, its ATS report, and optionally a job ad, the AI
-- analyses and the match. Deleting the row deletes every trace of it.
CREATE TABLE scans (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid REFERENCES users (id) ON DELETE CASCADE,
    anon_subject  text,          -- keyed hash of the IP, for anonymous scans
    claim_hash    bytea,         -- SHA-256 of the claim token kept in the anonymous visitor's cookie
    status        text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    error_code    text,
    filename      text NOT NULL,
    file_sha256   bytea NOT NULL,
    file_size     integer NOT NULL,
    pages         integer,
    char_count    integer,
    ats_score     integer,
    report        jsonb,         -- the sandbox output, validated
    job_text      text,
    ai_cv         jsonb,
    ai_job        jsonb,
    match         jsonb,
    ai_status     jsonb NOT NULL DEFAULT '{}'::jsonb,  -- {"cv":"queued|running|done|failed", ...}
    keep          boolean NOT NULL DEFAULT false,
    share_slug    text UNIQUE,
    shared_at     timestamptz,
    share_views   integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz,
    expires_at    timestamptz,   -- NULL: kept (account) or shared
    terms_accepted_at timestamptz, -- the uploader accepted the terms of use (AI processing included)
    -- A CV's successive versions (projects), and the engine that analysed it.
    project_id    uuid REFERENCES projects (id) ON DELETE SET NULL,
    version_label text,          -- "v1", "v2"... within its project
    engine_version text REFERENCES engine_versions (version),
    pdf_kept      boolean NOT NULL DEFAULT false, -- encrypted PDF kept with the report (accounts), for refreshes
    -- Keywords found, detected job family and its scores, the family chosen by
    -- the user, and the family it was counted under in the statistics (NULL:
    -- not counted yet).
    skills        jsonb,
    family        text,
    family_scores jsonb,
    family_override text,
    stats_family  text,
    job_skills    jsonb,
    job_family    text
);
CREATE INDEX scans_user_idx ON scans (user_id, created_at DESC);
CREATE INDEX scans_expires_idx ON scans (expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX scans_project_idx ON scans (project_id, created_at);

-- Daily quotas, per subject ("u:<uuid>" or "ip:<hmac>") and kind.
CREATE TABLE usage_counters (
    subject text NOT NULL,
    day     date NOT NULL,
    kind    text NOT NULL,
    count   integer NOT NULL DEFAULT 0,
    PRIMARY KEY (subject, day, kind)
);

-- Global AI spend per day: a circuit breaker against cost blow-ups.
CREATE TABLE ai_spend (
    day           date PRIMARY KEY,
    calls         integer NOT NULL DEFAULT 0,
    input_tokens  bigint NOT NULL DEFAULT 0,
    output_tokens bigint NOT NULL DEFAULT 0
);

-- One analysis run = one PDF through one engine version on one runner. It is
-- the job queue (claimed with SKIP LOCKED, under a lease) and the history.
CREATE TABLE analysis_runs (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    scan_id        uuid NOT NULL REFERENCES scans (id) ON DELETE CASCADE,
    engine_version text NOT NULL REFERENCES engine_versions (version),
    status         text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    runner_id      uuid REFERENCES runners (id) ON DELETE SET NULL,
    attempts       integer NOT NULL DEFAULT 0,
    lease_until    timestamptz,
    error_code     text,
    report         jsonb,
    score          integer,
    image_digest   text,
    duration_ms    integer,
    created_at     timestamptz NOT NULL DEFAULT now(),
    started_at     timestamptz,
    finished_at    timestamptz
);
CREATE INDEX analysis_runs_queue_idx ON analysis_runs (created_at) WHERE status = 'queued';
CREATE INDEX analysis_runs_lease_idx ON analysis_runs (lease_until) WHERE status = 'running';
CREATE INDEX analysis_runs_scan_idx ON analysis_runs (scan_id, created_at DESC);

-- Normalised keyword catalogue (skills, technologies, methods, languages),
-- synced at start-up from internal/skills/catalog.txt.
CREATE TABLE keywords (
    id         text PRIMARY KEY,                 -- slug of the canonical name
    name       text NOT NULL,
    kind       text NOT NULL,
    families   text[] NOT NULL DEFAULT '{}',     -- job families it points to; empty = any job
    aliases    text[] NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Anonymous statistics: counters only, no link to a scan, a user or a text.
-- source: 'cv' (analysed CVs) or 'job' (job ads pasted for a comparison).
CREATE TABLE document_stats (
    source text NOT NULL CHECK (source IN ('cv', 'job')),
    family text NOT NULL,
    docs   integer NOT NULL DEFAULT 0 CHECK (docs >= 0),
    PRIMARY KEY (source, family)
);
CREATE TABLE keyword_stats (
    source      text NOT NULL CHECK (source IN ('cv', 'job')),
    family      text NOT NULL,
    keyword_id  text NOT NULL REFERENCES keywords (id) ON DELETE CASCADE,
    docs        integer NOT NULL DEFAULT 0 CHECK (docs >= 0), -- documents that mention it
    occurrences bigint NOT NULL DEFAULT 0 CHECK (occurrences >= 0),
    PRIMARY KEY (source, family, keyword_id)
);
CREATE INDEX keyword_stats_top ON keyword_stats (source, family, docs DESC);

-- Proof-of-work captcha: a solved challenge is accepted once.
CREATE TABLE captcha_used (
    signature  text PRIMARY KEY,
    expires_at timestamptz NOT NULL
);

-- Audit log: who did what, from which IP, kept one year (French LCEN: hosts
-- keep the data that identifies the author of content for one year). No
-- foreign keys: the record outlives the account it is about; the actor's
-- email is copied for the same reason.
CREATE TABLE audit_log (
    id           bigserial PRIMARY KEY,
    created_at   timestamptz NOT NULL DEFAULT now(),
    action       text NOT NULL,              -- login, upload, scan_delete, admin_user_delete...
    actor_id     uuid,                       -- who acted (the admin while impersonating)
    actor_email  text,
    user_id      uuid,                       -- the account concerned
    target       text,                       -- scan, project, run or runner id
    ip           inet,
    user_agent   text,
    details      jsonb NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX audit_log_created_idx ON audit_log (created_at DESC);
CREATE INDEX audit_log_user_idx ON audit_log (user_id, created_at DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, created_at DESC);
CREATE INDEX audit_log_ip_idx ON audit_log (ip, created_at DESC);

-- +goose Down
DROP TABLE audit_log, captcha_used, keyword_stats, document_stats, keywords, analysis_runs, ai_spend, usage_counters,
    scans, projects, runners, engine_versions, login_tokens, sessions, users;
