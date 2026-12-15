# Observability

What tells you whether the service works, from outside as from inside. Three levels:

| Level | For | Where |
|---|---|---|
| Container health | Docker, Ansible | `api healthcheck`, `worker healthcheck`, `runner healthcheck` (built into the images) |
| Status page | an external monitor (Uptime Kuma, UptimeRobot, Better Stack, Gatus…), a human | `/status.json`, `/status/<component>`, `/healthz`, `/readyz`, the page `/en/status` |
| Metrics | Prometheus, VictoriaMetrics, Grafana Alloy, an OpenTelemetry collector | `/metrics` on a private port of each binary |

## Public endpoints

Served by the API, routed by the website's Caddy. No authentication, nothing sensitive: states, not machine
names or addresses.

| Endpoint | Answer |
|---|---|
| `GET /healthz` | `200 ok` when the process answers (no dependency checked) |
| `GET /readyz` | `200 ok` when the database answers, else `503` |
| `GET /status.json` | the full state as JSON (components with their figures, last 24 hours, 30 days, versions); `503` when a component is down |
| `GET /status` | redirects to the website's public status page (`/statut`, or `/en/status` for an English browser) |
| `GET /status/<component>` | `200 ok`, `200 degraded: …` or `503 down: …`; with `?strict=1`, "degraded" answers `503` too |

Adding `?strict=1` to `/status.json` does the same for the overall state.

### The public page

`/statut` (and `/en/status`), linked in the footer, reads `/status.json` every 30 seconds. It shows:
- the overall state;
- each component with its explanation and figures;
- the last 24 hours: finished analyses, service success rate, median and 95th percentile duration, median wait;
- a histogram of the last 30 days (the daily figures as text too);
- the versions in service (application, engine, antivirus and its signatures);
- the addresses to plug into a monitor.

Everything there can be published: states, counters and versions, never a machine name, an address or a CV. The
"service success rate" only counts the service's own failures (`internal`, `invalid_report`, `engine_mismatch`,
`file_missing`, `antivirus_missing`); a protected, too long, hostile or infected file does not lower it.

Components: `api`, `database`, `worker` (it holds the job queue, recent housekeeping), `runners` (analysis
machines seen in the last 2 minutes), `antivirus` (with `ANTIVIRUS_REQUIRED`: at least one runner with a working
ClamAV), `queue` (wait of the oldest analysis: degraded beyond 2 minutes, down beyond 10), `engine` (an engine
version is published), `ai` (when a key is set: daily budget spent = degraded).

The state is cached for 10 seconds: a monitor polling every 30 seconds costs one small query.

### Plugging in an external monitor

- **Availability**: `GET https://<domain>/healthz`, code 200 expected.
- **Whole service**: `GET https://<domain>/status.json`, code 200 expected (503 when down), and if needed the
  keyword `"status":"ok"`.
- **One alert per component**: `GET https://<domain>/status/runners?strict=1`, `/status/queue?strict=1`,
  `/status/antivirus`…

## Metrics

Each binary listens on a private port (`/metrics` and `/healthz`), never published by the proxy:

| Binary | Port | Variable |
|---|---|---|
| API | 9101 | `METRICS_ADDR` |
| worker | 9101 (published as 9102 on the host if needed) | `METRICS_ADDR` |
| runner | 9103 | `RUNNER_METRICS_ADDR` |
| hosts (node_exporter, Ansible) | 9100 | |

Every series starts with `atscan_`. Each binary only exposes its own (a runner without antivirus has no
`atscan_antivirus_*` series, hence no false alert).

**API**: `http_requests_total{route,code}` and `http_request_duration_seconds{route}`. The `route` label is the
router pattern (`GET /api/scans/{id}`), never the raw URL: cardinality stays bounded and unknown paths share
`unmatched`. Plus `analysis_runs_finished_total{engine,result}` (`ok` or the error code: `timeout`,
`too_complex`, `infected`…) and `analysis_run_duration_seconds{engine}`.

**Worker**:
- background jobs: `jobs_finished_total{kind,outcome}`, `job_duration_seconds`, `job_queue_wait_seconds`;
- AI: `ai_requests_total{model,result}` (`ok`, `budget`, `api_error`, `refused`, `truncated`, `invalid`) and
  `ai_tokens_total{model,direction}`;
- the state read from the database at scrape time (15 s cache):
  - the queue: `analysis_runs{state}`, `analysis_queue_oldest_seconds`, `analysis_runs_24h{status,error_code}`;
  - the machines: `runners{state}`;
  - the data: `users`, `scans{kind}`, `scans_today`, `scans_expired_pending_purge`;
  - AI: `ai_tokens_today`, `ai_daily_token_budget`;
  - jobs: `jobs_pending`, `jobs_discarded_24h`, `worker_leader`,
    `housekeeping_last_success_timestamp_seconds`, `engine_published_info{version}`.

**Runner**:
- analyses: `runner_jobs_total{result}`, `runner_sandbox_seconds`, `runner_busy_slots`, `runner_slots`,
  `runner_engine_available{version}`;
- the link with the API: `runner_last_api_contact_timestamp_seconds`;
- with ClamAV: `antivirus_up`, `antivirus_scans_total{result}` (`clean`, `infected`, `error`),
  `antivirus_scan_seconds`.

All: `build_info{binary,version}`, and the standard Go and process metrics.

## Alerts and dashboard

- [monitoring/alerts.yml](../monitoring/alerts.yml) holds 21 Prometheus rules, checked with `promtool`.
  - **Availability**: API, worker, no runner online, runner unreachable.
  - **Analyses**: queue waiting, stuck analyses, error rate, slow sandbox.
  - **Antivirus**: clamd silent, infected file, scan errors.
  - **HTTP**: 5xx rate, latency.
  - **Background jobs**: late housekeeping, discarded jobs, AI budget, model errors.
  - **Hosts**: disk, memory, host unreachable.
- [monitoring/grafana/dashboards/atscan.json](../monitoring/grafana/dashboards/atscan.json) is the "AuditMyCV ·
  overview" dashboard. Its rows: service state, HTTP, analyses, antivirus, AI, background jobs and data, hosts.

### Locally (docker compose)

```bash
docker compose --profile monitoring up -d      # or: docker compose -f compose.dev.yaml --profile monitoring up -d
```

Prometheus: http://127.0.0.1:9090 (targets found through Docker's DNS, including with `--scale runner=3`).
Grafana: http://127.0.0.1:3000 (first sign-in `admin` / `admin`, then a new password), dashboard by default.

### In production (Ansible)

`playbooks/monitoring.yml` (included in `site.yml`) deploys on the `monitoring` group:
- Prometheus (30 days);
- Alertmanager, which sends email or a webhook (`alert_email_to`, `alert_webhook_url`);
- Grafana, behind Caddy on `grafana.<domain>`, open to `admin_cidrs` only, password in the vault;
- a **blackbox exporter**, which probes the public site like a visitor: `/healthz`, `/status.json` (state `ok`
  or `degraded` expected), the home page.

On every host, node_exporter. Ports 9100 and 9103 are only open to the monitoring hosts (`monitoring_cidrs`, host
firewall). The API and the worker publish their metrics on no port: Prometheus reads them over the Docker network
when it runs on the control host. Otherwise it goes through `control_metrics_publish_ip`, a **private** address
(ports published by Docker bypass the host firewall). Metrics travel in clear: with a private network or a VPN
between the machines, set `metrics_address` per host.

`ansible-playbook playbooks/ops.yml -t health` shows the containers' health and the public state.

## Logs

Every binary writes JSON to standard output (`log/slog`), collected by Docker (`local` driver, rotation at 5 × 20
MB) or by an agent (Grafana Alloy, Vector, vlagent) towards Loki or VictoriaLogs. Events worth following:
- `run finished` (engine, duration, error code);
- `infected PDF refused` (signature found);
- `antivirus unavailable`;
- `runner without antivirus: no job given`.
