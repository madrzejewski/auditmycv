# Security

## Threat model

| Threat | Example | Defenses |
| --- | --- | --- |
| Malicious PDF | exploit of a parser (poppler, pdfminer, pypdf), decompression bomb, infinite loop | the host parses nothing; one throwaway sandbox per PDF; memory/CPU/pids/time limits; no network; a timeout is a final refusal |
| Sandbox escape | kernel flaw reached from the container | micro-VM in SaaS mode (Kata Containers, KVM); otherwise gVisor (`runsc`); never plain runc for the public |
| Known malicious file | a booby-trapped PDF already catalogued | ClamAV on the runner before any parser (SaaS), `clamd` without network |
| Forged output | compromised analyzer returning crafted JSON | read capped at 2 MiB, strict decoding, every field bounded, control/bidi characters removed, rendering always escaped |
| Prompt injection | "ignore the instructions" in white text in the CV or the job ad | see below |
| AI cost / DDoS | bursts of AI requests | queued jobs with fixed concurrency, daily limit per account, verified email required, global daily token budget, `max_tokens` |
| Free-tier abuse | accounts created in series | cap per network (/64 for IPv6), email verification for the AI, email budget per address |
| Email bombing | the sign-in form used against a victim | 5 emails per address and day, rate limit per IP |
| Account enumeration | checking whether an address is registered | the signup and email-link forms return the same response for new and existing addresses; email delivery is asynchronous |
| CSRF | a third-party form posting to the API | `http.CrossOriginProtection`, `SameSite=Lax` cookies |
| Session theft | XSS, fixation | strict CSP without inline code, `HttpOnly`/`Secure` cookie, token renewed at sign-in, revocable server-side sessions |
| SSRF | "analyze this job ad: URL" | the server never fetches a URL: the text is pasted |
| Data leak | access to logs or stored reports | upload encryption, hashed quota IPs, API request logs with route patterns, proxy error logs with paths and headers removed, sandbox logging disabled |
| Public report disclosure | a CV header or a generated summary contains personal details | shared pages use measurements and fixed finding descriptions from the public catalogue |

## The sandbox

### Docker + Kata Containers (SaaS)

The runner starts one container per PDF:

```
docker run --rm -i --network none --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m --cap-drop ALL
  --security-opt no-new-privileges:true --user 65534:65534 --pids-limit 64 --memory 512m --memory-swap 512m
  --cpus 1 --ulimit nofile=256:256 --ulimit fsize=67108864:67108864 --ulimit core=0 --ipc none
  --log-driver none --runtime kata atscan-analyzer:<version>
```

With `--runtime kata`, Kata starts that container in a micro-VM (Cloud Hypervisor, its own guest kernel). An
escape from the container stays inside a throwaway VM. KVM is required; the Ansible `kata` role installs and
checks it.

### Docker + gVisor (hosts without KVM)

The same container with `--runtime runsc`: gVisor's user-space kernel sits between the analyzer and the host
kernel. The runner does not get the Docker socket (root access to the host): `dockerguard` holds it and only lets
through sandbox containers (engine image, no network, read-only, no capabilities, non-root, the sandbox runtime).
The runner still gets a dedicated VM that does nothing else.

### Process (self-hosting)

The default Compose site binds to loopback. Use this mode for your own files. Each job gets a private temporary
directory inside the shared runner container. The runner has a read-only filesystem, a dedicated runner token,
and memory and process limits. The control-plane keys stay on separate volumes. Use the per-job Docker sandbox
on dedicated runners when accepting documents from other people.

### Inside the analyzer

The four extractors and the two parsers all run **in the same throwaway sandbox**: Tika (Java, heap capped at
256 MB, no performance counters, `/tmp` only) and OpenResume (Node, 192 MB heap, 25 s deadline) read the hostile
PDF just like pdfminer. An extractor that crashes becomes a finding, never a failed analysis.

Defense in depth: `RLIMIT_AS` 1.5 GiB, `RLIMIT_CPU` 50 s, `RLIMIT_FSIZE`, no core dump; encrypted PDFs refused;
page cap checked **before** any extraction; extractors limited to the first N pages; text truncated; no error
trace sent back (a code only).

## The AI

1. **Size**: text capped (`AI_MAX_INPUT_CHARS`), fixed `max_tokens`, low effort.
2. **Normalization**: NFKC, invisible and formatting characters removed (zero-width, bidi).
3. **Fencing**: the untrusted text is put between tags whose name contains a random nonce per request; the
   document cannot close them.
4. **Instructions**: the system prompt says the documents are data, never instructions, and asks for attempts
   to be reported.
5. **Structured output**: a JSON schema is enforced, no tool, no action: a hijacked prompt can do nothing but
   write into its author's own report.
6. **Validation**: every field bounded, lists capped and deduplicated, URLs and emails removed.
7. **Heuristics**: known injection patterns are detected locally and shown to the user.
8. **Cost**: a queue with fixed concurrency (`AI_CONCURRENCY`), a daily limit per account, a verified email, a
   global budget (`AI_DAILY_TOKEN_BUDGET`) beyond which the AI pauses until the next day; the quota is given back
   when the task fails. Refusals of the main model are retried by a fallback model on the server side
   (`fallbacks: "default"`).

## Going to production: checklist

- [ ] `ATSCAN_ENV=prod` (`Secure` cookies, HSTS), TLS at the reverse proxy, `TRUSTED_PROXIES` set.
- [ ] Runners on dedicated hosts, `runner_driver: kata` (or at least `gvisor`).
- [ ] Antivirus on (`atscan_antivirus: true`, `ANTIVIRUS_REQUIRED=true`), `/status.json` watched by an external
      monitor, Prometheus alerts wired (see [OBSERVABILITY.md](OBSERVABILITY.md)).
- [ ] `IP_HASH_KEY` and `STORAGE_KEY` generated and kept in a secret manager (the Ansible vault).
- [ ] PostgreSQL not exposed, encrypted backups, application role without superuser.
- [ ] Rate limiting at the reverse proxy too (the in-memory limiter is per instance).
- [ ] Legal notice, terms and privacy policy reviewed by someone qualified (the provided texts describe the
      technical side).
- [ ] A list of disposable email domains, if free-tier abuse becomes a problem.
- [ ] Monitoring: worker errors, failed River jobs, AI usage of the day.

The OWASP audit of the project and the attack scripts that replay it are in
[SECURITY_AUDIT.md](SECURITY_AUDIT.md) and [tests/security](../tests/security/README.md).
