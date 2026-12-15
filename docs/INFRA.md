# Infrastructure (SaaS mode)

This is how the public service runs, deployed with Ansible. To run AuditMyCV on your own machine, `docker
compose up` is enough: see the [README](../README.md).

## Overview

```
                    Internet
                       │ 443
              ┌────────▼─────────┐  "control" host
              │ Caddy (TLS)       │  /runner/*: runner IPs only
              │  ├─ web (static)  │──── PostgreSQL (data, River jobs, analysis queue)
              │  ├─ API           │     AI (Claude), housekeeping
              │  └─ worker        │
              └────────▲─────────┘
                       │ HTTPS, outgoing only (pull)
     ┌─────────────────┼──────────────────┐
┌────┴─────┐     ┌─────┴────┐       ┌─────┴────┐   "runners" fleet (VMs with KVM)
│ runner-1 │     │ runner-2 │  ...  │ runner-N │   ClamAV first, then 1 micro-VM per PDF
└──────────┘     └──────────┘       └──────────┘   (Kata Containers; gVisor without KVM)
                                                     no database, no secrets: one token each
       ▲ metrics (9100, 9103: monitoring hosts only)
┌──────┴───────────┐
│ monitoring        │  Prometheus, Alertmanager, Grafana, blackbox probes of the public site
└──────────────────┘   (on the control host by default)
```

Three ways to run AuditMyCV, from the least to the most isolated:

| | Command | Sandbox of a PDF | Antivirus | For |
|---|---|---|---|---|
| Self-hosting | `docker compose up -d` | a process in the runner's container (`process`) | optional (`--profile antivirus`) | your own CVs |
| Development | `make dev` (`compose.dev.yaml`) | one hardened container per PDF (`docker`, Docker socket) | optional | development |
| Public service | Ansible | one micro-VM per PDF (Kata), runners on their own VMs | ClamAV, required | the public |

**Control plane** (`control`): what holds the data and the secrets. **Data plane** (`runners`): what touches the
hostile PDFs, and nothing else.

## Runners: the pull model

An analysis machine **registers once**, then **pulls** its jobs from the API.

1. **Registration**: the runner presents `RUNNER_REGISTRATION_TOKEN` (a shared secret, in the Ansible vault) to
   `POST /runner/v1/register` and gets **its own token** (only its SHA-256 is stored). The file
   `/etc/atscan-runner/runner.json` (0600) keeps it; Ansible does not register a machine that already has one.
2. **Loop**: each slot (`runner_slots`, about one per vCPU) asks for a job and announces the engine versions it
   holds. The API answers with the oldest matching job, claimed with `FOR UPDATE SKIP LOCKED` under a 2-minute
   **lease**, extended by heartbeats.
3. **Run**: the runner downloads the PDF (HTTPS, token), **has ClamAV scan it** (see below), starts a fresh
   sandbox with the image of the requested version and sends the report back. **The API validates the report
   again** (strict decoding, engine version checked): a compromised runner cannot inject more than a compromised
   analyzer.
4. **Failures**: a runner that disappears lets its lease expire; the worker requeues the job (3 attempts, then a
   "timeout" failure: a PDF that brings runners down is treated as hostile). A local problem (Docker missing…)
   **releases** the job at once to another runner.
5. **Clean stop**: on SIGTERM, the runner stops taking jobs and **finishes the ones in hand** (90 s), so
   deployments lose no analysis.

Why pull rather than an orchestrator that pushes: nothing to open towards the runners (no inbound port, no
inventory to keep on the API side), adding a VM means registering it, removing it means stopping it (or
`runners disable`), and the queue stays in PostgreSQL, transactional, with no broker to run.

| Command (in the API container) | Role |
| --- | --- |
| `api runners list` | runners, labels, announced engine versions, last contact, IP |
| `api runners disable NAME` / `enable` | take a machine out / back (its token is refused) |
| `api queue` | analyses of the last 24 hours, by status |
| `api engine list` / `publish` / `retire` | engine versions |

## Isolating PDFs on the runners

| `runner_driver` | What isolates a PDF | Requirement |
|---|---|---|
| `kata` (default) | each sandbox container in its own Kata Containers **micro-VM** (Cloud Hypervisor), with its own guest kernel; the container keeps its limits (no network, read-only root, nobody user, memory, pids) | KVM (bare metal or nested virtualization) |
| `gvisor` | the same hardened container, under gVisor's user-space kernel | none |

The runner stays a container that starts sandboxes through the host's Docker (`--runtime kata` or `runsc`): an
analyzer that escaped its container would land in a throwaway VM (Kata) or in gVisor's kernel, not on the host
kernel. The `kata` role installs the official static release (SHA-256 checked, `kata_sha256`), creates the shim
of the chosen hypervisor and checks the host with `kata-runtime check`.

> **Kata is currently broken for this use** (Kata 3.32, December 2026): when the runner closes the sandbox's
> stdin after sending the PDF, Kata's Go shim also closes its stdout, so every report longer than 32 KB is cut
> and the analysis fails (`decode report: unexpected EOF`). Fix pending upstream (kata-containers PR 14057). Use
> `runner_driver: gvisor` until a Kata release contains it. Kata before 3.32 also fails with Docker 29
> ("invalid namespace type", issue 13080).

## Antivirus

Every PDF goes through **ClamAV** on the runner, before any other tool:

1. The runner streams the file to `clamd` over its Unix socket (`INSTREAM`: nothing is written to disk).
2. Clean file: the analysis goes on, and the report says "checked by the ClamAV x.y antivirus (signatures n)".
3. Infected file: no analysis, final failure `infected`, the PDF is deleted, the signature is logged
   (`infected PDF refused`) and counted (`atscan_antivirus_scans_total{result="infected"}`).
4. `clamd` silent: the runner takes **no job** (it reports itself "paused"); PDFs wait in the queue for a runner
   that can scan, and the status page shows the antivirus as down. An error during a scan releases the job.

`clamd` reads hostile files: it runs **without network**. `freshclam`, which downloads the signatures, has the
network but sees no file. The two containers share the signature folder; the runner reaches `clamd` through a
socket in a mounted folder. Count about 1.5 GB of extra memory per runner.

On the API side, `ANTIVIRUS_REQUIRED=true` (set by Ansible when `atscan_antivirus` is true): a runner that
announces no antivirus gets no job, and a result without a verdict is refused (`antivirus_missing`). The website
then shows an "Antivirus scan" step while processing.

## Engine versions and traceability

The **engine** is the `atscan-analyzer` image: extractors, checks, parsers, score. Its version
(`analyzer/VERSION`, semver) changes as soon as a report could change for the same PDF.

- The image carries the `org.atscan.engine.version` label and a manifest, `/opt/atscan/engine.json` (exact
  versions of pdftotext, pdfminer, pypdf, Tika, Java, Node, the OpenResume commit, hashes of the analysis code).
- Every report contains that manifest (`engine`); the API refuses a report whose version does not match the job.
- Database:
  - `engine_versions`: version, image, image **digest** (recorded on its first run), tools, changelog, publication
    and retirement dates;
  - `analysis_runs`: each pass of a PDF through an engine (version, runner, digest, duration, report, error): it
    is both the work queue and the history;
  - `scans.engine_version`: the version of the report shown (the latest finished one).
- `GET /api/engines`: each version and what it is made of.

**Refresh**: an account's report keeps its encrypted PDF; "Refresh" creates a new run with the current version.
The old report stays on screen until the new one is done, and the history keeps both. Anonymous reports do not
keep their PDF: it has to be uploaded again.

**Release a version**:

```bash
echo 2.3.0 > analyzer/VERSION && $EDITOR analyzer/CHANGELOG.md
make release-engine REGISTRY=ghcr.io/madrzejewski     # refuses to overwrite a published version
# inventory: atscan_engines: ["2.2.2", "2.3.0"]
ansible-playbook playbooks/release-engine.yml -e engine_version=2.3.0 -e "engine_changelog='Table extraction'"
```

The playbook installs the image on every runner first, **then** publishes the version: no job ever waits for an
engine no runner has. An old version can stay on the runners until its jobs finish, then be retired (`ops.yml -t
retire`) and removed from `atscan_engines` (Ansible then deletes the image from the runners). Retiring a version
moves its queued analyses to the current version: none waits for an engine that is going away.

## Projects and timeline

A **project** groups the successive versions of a CV (v1, v2…). The timeline compares each version with the
previous one: problems fixed and new problems. When the versions were analyzed by different engines, the page
says so and offers to **refresh them all** with the current version, for a like-for-like comparison.

## Images and registry

| Image | Contents | Version |
| --- | --- | --- |
| `atscan-api` | Go API, distroless, non-root | `atscan_version` |
| `atscan-web` | static Astro site + Caddy (proxy for /api, /r); built with `SITE_URL` | `atscan_version` |
| `atscan-worker` | control-plane jobs, distroless, non-root | `atscan_version` |
| `atscan-runner` | the runners' agent (+ Docker CLI) | `atscan_version` |
| `atscan-analyzer` | the engine (Python, poppler, Java/Tika, Node/OpenResume) | `analyzer/VERSION`, **immutable** |

GitHub Actions publishes these five images under `ghcr.io/madrzejewski`. Each image carries the source
repository label. A fork's workflow uses its own GitHub owner as the registry namespace. Override
`registry_namespace` in its Ansible inventory accordingly.

### Publishing from GitHub

Enable GitHub Actions on the repository and allow the official checkout and Go setup actions. The workflow
requests `contents: read` and grants `packages: write` to the publication job. GitHub supplies its
short-lived `GITHUB_TOKEN`. Optional repository **Actions variables** are `SITE_URL`, `PUBLIC_DONATE_URL`
and `PUBLIC_REPO_URL`. The defaults use `https://auditmycv.com` and link to the current GitHub repository.

Pull requests and pushes to `main` run the tests. A version tag also publishes the application images after
the tests pass. The engine is published when its own version is missing. To publish the security update from
the public checkout, push the reviewed workflow and tag that commit:

```bash
git push origin main
git tag v1.0.1
git push origin v1.0.1
```

Wait for **Actions → Test and publish images → publish** to succeed before running Ansible. You can also use
**Run workflow** to publish an explicit application version from the selected ref. The public Git repository
contains the release workflow and example inventory. SSH, SMTP, database and Vault credentials belong on
the deployment machine. [Release workflow](../.github/workflows/release.yml)

GHCR creates new packages as private by default. For private images, give the deployment account read
access to the five packages. In the private inventory, set `registry_username` to that GitHub login and
sign in to GitHub with that account. [Create a classic token for package downloads](https://github.com/settings/tokens/new?scopes=read%3Apackages).
Give it a name and an expiration date, select only `read:packages`, then click **Generate token**.
Copy the token into the encrypted inventory using `ansible-vault edit` as shown below. The YAML key is
`vault_ghcr_read_token`. For anonymous pulls, explicitly make all five packages public and set
`registry_username: ""` in the inventory.
[GitHub Container Registry documentation](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

### Upgrading an existing installation

Configure SMTP and verify email delivery before upgrading the API and worker. Take a PostgreSQL backup and
stop both old processes before applying the account migration. Start the new API and worker together.
All control-plane processes that can run migrations, including operator commands, require `SMTP_HOST`
outside development.
The migration expires existing sign-in links and sessions and clears all saved passwords, including those of
administrators. Accounts, roles and CVs stay in place. Users can request a new email link, sign in and choose
a new password. The Ansible control role runs `create-admin` with the configured vault password for its
administrator. For other administrators, request a fresh email link or run `/api create-admin EMAIL -` in
the API container and supply the intended password on standard input.

For the production upgrade from app **1.0.0** and engine **2.2.1**, set `atscan_version: "1.0.1"`,
`atscan_engines: ["2.2.2"]` and the GHCR namespace in the existing inventory. Keep the existing Vault
password, database, storage keys and runner registrations. From the project root on the deployment machine:

```bash
cd ansible
export ANSIBLE_INVENTORY="$PWD/inventories/prod/hosts.yml"
export ANSIBLE_VAULT_PASSWORD_FILE="$PWD/inventories/prod/.vault-pass"
ansible-galaxy collection install -r requirements.yml
ansible-vault edit inventories/prod/group_vars/all/vault.yml  # add vault_ghcr_read_token for private pulls
ansible-playbook playbooks/site.yml --tags prefetch
ansible-playbook playbooks/ops.yml --tags status
```

The prefetch step checks the SMTP host setting, logs in for private images and pulls all five image types on
the machines that use them. It leaves the running services available. Confirm that a real sign-in email arrives,
then start a maintenance window, pause new uploads, and allow running analyses to finish. Run each step after the
previous one succeeds:

```bash
(
  set -e
  ansible runners -b -m command -a 'docker stop --time 90 atscan-runner'
  ansible control -b -m command -a 'docker stop atscan-api atscan-worker'
  ansible-playbook playbooks/ops.yml --tags backup
  ansible-playbook playbooks/control.yml
  ansible-playbook playbooks/release-engine.yml -e engine_version=2.2.2
  ansible-playbook playbooks/ops.yml --tags retire -e engine_version=2.2.1
  ansible-playbook playbooks/ops.yml --tags health,status
)
```

The backup task saves a new mode-0600 dump on the database host, reads the full archive with `pg_restore`
and prints its path. Keep a copy with your deployment backups. The control playbook applies the database
migrations and proxy changes. The engine playbook updates the
runner and Docker guard, then publishes the new engine to the API. Retiring the old version moves its
queued analyses to the current engine. Existing reports retain their recorded version. Before reopening
uploads, check that the runner is online, sign in and analyze a test PDF. Review access and retention for
logs collected before the upgrade.

On an existing local Compose install, let queued and running analyses finish before replacing the runner.
When using `compose.dev.yaml`, set `AUTO_PUBLISH_ENGINES=true` in the existing development `.env`,
or publish `2.2.2` explicitly. After the new runner is online, run
`docker compose exec api /api engine list`. Once `2.2.2` is available, retire the old version with
`docker compose exec api /api engine retire 2.2.1` to move queued work to the current engine.
Use `docker compose -f compose.dev.yaml` for both commands on the development stack.

## Ansible

```
ansible/
  ansible.cfg, requirements.yml        collections community.docker, ansible.posix
  inventories/example/                  hosts.yml + group_vars (all, control, runners, monitoring), vault.yml.example
  playbooks/
    bootstrap.yml                       once per new host, as root: admin_user, then root's SSH login closed
    site.yml                            everything (control, runners, then monitoring)
    control.yml                         PostgreSQL, Caddy, website, API, worker (+ optional registry)
    runners.yml                         the fleet, rolling (-l atscan-runner-3 for a new VM)
    monitoring.yml                      Prometheus, Alertmanager, Grafana, blackbox probes
    release-engine.yml                  a new engine version
    ops.yml                             -t status | health | disable | enable | retire
  roles/
    common          packages, automatic updates, hardened SSH (optional admin_user, root login closed), sysctl,
                    nftables firewall (rules computed from the host's groups: the same firewall whatever the play)
    docker          Docker CE (signed repository), hardened daemon, optional gVisor and Kata runtimes
    kata            Kata Containers (static release, hash checked), shim, KVM check
    clamav          freshclam (network, no file) + clamd (no network, shared socket)
    node_exporter   host metrics, host network, behind the firewall
    postgres        PostgreSQL in a container, not published, nightly backup
    caddy           non-root, automatic TLS, /runner/* limited to the runner IPs, Grafana limited to admin_cidrs
    atscan_control  website, API, worker (waits for health), 0600 environment file, optional admin account
                    (the vault's password is passed on standard input)
    atscan_runner   engine images, ClamAV, registration, dockerguard, non-root runner container, removal of
                    old engines
    monitoring      Prometheus, Alertmanager (email, webhook), provisioned Grafana, blackbox exporter
    registry        optional private registry
```

Getting started:

```bash
cd ansible
python3 -m venv .venv && .venv/bin/pip install ansible-core
.venv/bin/ansible-galaxy collection install -r requirements.yml
cp -r inventories/example inventories/prod          # addresses, domain, versions
cp inventories/prod/group_vars/all/vault.yml.example inventories/prod/group_vars/all/vault.yml
$EDITOR inventories/prod/group_vars/all/vault.yml && .venv/bin/ansible-vault encrypt inventories/prod/group_vars/all/vault.yml
.venv/bin/ansible-playbook -i inventories/prod playbooks/bootstrap.yml --ask-vault-pass   # once per new host (see below)
.venv/bin/ansible-playbook -i inventories/prod playbooks/site.yml --ask-vault-pass
# first install only: publish the engine, or every upload answers "under maintenance"
.venv/bin/ansible-playbook -i inventories/prod playbooks/release-engine.yml --ask-vault-pass -e engine_version="$(cat ../analyzer/VERSION)"
```

Ansible's account: with `admin_user: deploy` (and `ansible_user: deploy`, `ansible_become: true`), Ansible logs in
as a sudo user, never as root. `playbooks/bootstrap.yml` runs once on a new host: it connects as root (or
`-e bootstrap_user=debian`), creates the user with root's SSH keys (or `admin_ssh_keys`), checks that a new
connection as that user becomes root, and only then sets `PermitRootLogin no`. If the check fails, root's login
stays open. Without `admin_user`, root keeps a key-only login.

Add an analysis machine: add it to the `runners` group, then
`ansible-playbook -i inventories/prod playbooks/runners.yml -l new-vm --ask-vault-pass`.

### Network security

- control: inbound 80/443 (Caddy) and SSH from `admin_cidrs`; PostgreSQL and the API are published on no port.
- runners: **no inbound traffic** except admin SSH and the metrics (9100, 9103) from the monitoring hosts;
  outbound HTTPS to the API, the registry and the ClamAV signature mirrors. The runner container uses the host
  network: a port published by Docker would bypass the firewall.
- API and worker metrics: read over the Docker network, or on a **private** address
  (`control_metrics_publish_ip`), never public. See [OBSERVABILITY.md](OBSERVABILITY.md).
- `/runner/*`: refused by Caddy outside the runner IPs, on top of the token.
- **The runner never holds the Docker socket.** `dockerguard` (same image, own container, non-root in the `docker`
  group, no network) holds it and serves the runner a filtered socket: create a container only of the engine
  images, with no network, read-only root, `cap-drop ALL`, `no-new-privileges`, a non-root user, memory and pids
  limits, no log, the sandbox runtime (`kata` or `runsc`) and its label; then attach, start, wait, remove
  containers that carry the label, inspect the engine images. Everything else (privileged, mounts, devices, host
  namespaces, another image, `exec`, `ps`...) gets a 403, logged. The create body is an allow list: an unknown or
  differently cased field must be empty, a duplicate key is refused. The runner itself runs as uid 65532, without
  capabilities, read-only.
- Runners only know their token: a compromised VM reads neither the database, nor PDFs other than the ones it is
  given, nor the keys (Claude, SMTP); one command disables it.

### Behind another reverse proxy (Nginx Proxy Manager, Cloudflare)

When another proxy terminates TLS in front of the control host, list the addresses it connects from in
`caddy_trusted_proxies` (group_vars of the control host): Caddy then serves plain HTTP on port 80 only, gets no
certificate, and the API takes the visitor's address from `X-Forwarded-For` only through these proxies (daily
limits and the audit log depend on it). With Cloudflare in front, add its ranges
(<https://www.cloudflare.com/ips/>). A runner on that same host calls the API locally:
`runner_api_url: http://127.0.0.1` and `runner_source: [127.0.0.0/8, 172.30.0.0/24]` in its host_vars.

### A runner at home (Proxmox, WireGuard)

A runner only calls out: it asks the API for work over HTTPS and receives nothing. So it can run anywhere, a VM
at home included, with **no port opened and no reverse proxy** (Nginx Proxy Manager or other) in front of it.
Two things need an address the control plane knows: the `/runner/*` allow list at the proxy, and Prometheus,
which scrapes the runner's metrics.

**With a WireGuard tunnel (recommended)**: stable private addresses, metrics through the tunnel, and a home
Internet address that may change. Bring your own tunnel (on the runner VM, a router or a firewall), for example
the control host at `10.8.0.1` and the runner at `10.8.0.2`, with `PersistentKeepalive` on the home side, so
nothing has to reach your home. Then, in the inventory:

```yaml
# host_vars/home-runner-1.yml
ansible_host: 192.168.10.50      # how Ansible reaches it (your LAN)
runner_source: 10.8.0.2          # what the control plane sees: /runner/* allowed from here
runner_api_ip: 10.8.0.1          # the runner reaches atscan_domain through the tunnel (same certificate)
metrics_address: 10.8.0.2        # Prometheus scrapes it through the tunnel
```

```yaml
# group_vars/all/main.yml
admin_cidrs: [203.0.113.7/32, 192.168.10.0/24]   # SSH: your public address and your LAN
monitoring_cidrs: [10.8.0.1/32]                  # the runner accepts metrics scrapes from the tunnel only
```

If WireGuard ends on the control host itself, open its port there:
`firewall_extra: [{port: 51820, proto: udp, from: ["0.0.0.0/0"]}]` (host_vars of the control host).

**Without a tunnel**: `runner_source` is your home's public address (with a dynamic address, every change
locks the runner out until you run `playbooks/control.yml` again). The runner reaches the API over the
Internet, and Prometheus cannot scrape it unless you forward ports 9100 and 9103 to it: the status page and
`ops.yml -t status` still show it.

**The Proxmox VM**:

- **Kata needs KVM inside the VM**: set the VM's CPU type to `host` (nested virtualization is on by default
  on recent Proxmox kernels: `cat /sys/module/kvm_intel/parameters/nested` or `kvm_amd`, on the Proxmox host,
  says `Y` or `1`). Without it, use `runner_driver: gvisor`.
- **Size**: 2 vCPU and 4 GB of RAM for one or two sandboxes (ClamAV takes about 1.5 GB), 20 GB of disk for the
  images.
- **Isolate it from your network**: the VM opens PDFs sent by strangers. Put it on its own VLAN or bridge and,
  with the Proxmox firewall (or your router), let it reach only the Internet (HTTPS, DNS, NTP) and the
  WireGuard endpoint, never your LAN; allow SSH from your admin machine only. The VM's own firewall (role
  `common`) filters what comes in, not what goes out: the Proxmox firewall is what protects your home if the
  VM is compromised.

## What has been tested

Tested:
- **Self-hosting** (`docker compose up`, no `.env`):
  - the keys are generated and the runner registers by itself;
  - the access and admin test suites pass;
  - hostile PDFs produce a report (decompression bomb in 53 s, runner memory stable).
- **ClamAV**:
  - a clean file is analyzed in 30 to 260 ms;
  - a file carrying a test signature is refused (`infected`);
  - while `clamd` is down, PDFs wait then go through, and the status page shows it.
- **Development stack**: the full security suite (`make test-security`).
- **dockerguard**, with the real docker CLI, from a non-root, read-only runner container:
  - a sandbox runs, stdin and a 300 KB stdout go through, `docker rm -f` stops it;
  - refused: privileged, `/` mount, `CAP_SYS_ADMIN`, device, host PID or network, unmasked `/proc`,
    `seccomp=unconfined`, another image, root user, another entrypoint, no label, other names, another runtime,
    `ps`, `info`, removing or inspecting a container that is not a sandbox.
- **bootstrap.yml** on a Debian container: root refused afterwards, `deploy` logs in with sudo, a rerun changes
  nothing.
- **Monitoring**:
  - Prometheus scrapes the three binaries and the 21 rules evaluate without false alerts;
  - `promtool` validates the rules and the configuration rendered by Ansible;
  - Grafana provisions the dashboard and queries Prometheus.
- **Ansible**: `ansible-lint` (production profile) with no finding, templates (Prometheus, Alertmanager,
  daemon.json, firewall) rendered with the example inventory.

**Not run yet**: the playbooks on real VMs and Kata Containers (no KVM host was available). Try them on a staging
environment first, with `kata-runtime check` on each runner.
