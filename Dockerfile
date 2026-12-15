# ATScan images. Build from atscan/ (make images):
#   api     HTTP API, and the admin commands              (control plane)
# The website is its own image: web/Dockerfile (static Astro build + Caddy).
#   worker  AI, housekeeping jobs                        (control plane)
#   runner  analysis agent of a worker machine           (data plane, untrusted zone)
# The analysis engine itself is a separate image: analyzer/Dockerfile.

# ----------------------------------------------------------------- backend --
FROM docker.io/library/golang:1.27 AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# The version shown by /status and the atscan_build_info metric.
ARG VERSION=dev
RUN LDFLAGS="-s -w -X atscan/internal/metrics.Version=${VERSION}" \
 && CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o /out/runner ./cmd/runner \
 && CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o /out/dockerguard ./cmd/dockerguard \
 && mkdir -p /out/uploads /out/secrets

# --------------------------------------------------------------------- api --
# Distroless: no shell, no package manager, non-root.
FROM gcr.io/distroless/static-debian12:nonroot AS api
COPY --from=backend /out/api /api
# Owned by the non-root user: a named volume mounted here inherits it.
COPY --from=backend --chown=65532:65532 /out/uploads /data/uploads
# Self-hosting: generated keys (ATSCAN_SECRETS_DIR), on a named volume.
COPY --from=backend --chown=65532:65532 /out/secrets /data/secrets
COPY --from=backend --chown=65532:65532 /out/secrets /data/registration
ENV HTTP_ADDR=:8080
# 8080 public HTTP; 9101 /metrics and /healthz, never published.
EXPOSE 8080 9101
USER nonroot:nonroot
HEALTHCHECK --interval=15s --timeout=5s --start-period=30s --retries=3 CMD ["/api", "healthcheck"]
ENTRYPOINT ["/api"]

# ------------------------------------------------------------------ worker --
# Control plane: database and secrets, no Docker socket, no PDF parsing.
FROM gcr.io/distroless/static-debian12:nonroot AS worker
COPY --from=backend /out/worker /worker
COPY --from=backend --chown=65532:65532 /out/uploads /data/uploads
COPY --from=backend --chown=65532:65532 /out/secrets /data/secrets
COPY --from=backend --chown=65532:65532 /out/secrets /data/registration
EXPOSE 9101
USER nonroot:nonroot
HEALTHCHECK --interval=15s --timeout=5s --start-period=30s --retries=3 CMD ["/worker", "healthcheck"]
ENTRYPOINT ["/worker"]

# One-shot self-host registration. Only this process exchanges the registration
# credential for the token used by the local analysis runner.
FROM gcr.io/distroless/static-debian12:nonroot AS runner-register
COPY --from=backend /out/runner /runner
COPY --from=backend --chown=65532:65532 /out/secrets /var/lib/atscan-runner
USER nonroot:nonroot
ENTRYPOINT ["/runner", "register"]

# ------------------------------------------------------------------ runner --
# Data plane: pulls jobs from the API, starts one sandbox per PDF through the
# host's Docker (docker driver, with Kata or gVisor in production). In
# production it reaches Docker only through dockerguard (same image, its own
# container), which lets through the sandbox containers and nothing else.
FROM docker.io/library/debian:trixie-slim AS runner
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates docker-cli \
 && apt-get clean && find /var/lib/apt/lists -type f -delete
COPY --from=backend /out/runner /usr/local/bin/runner
COPY --from=backend /out/dockerguard /usr/local/bin/dockerguard
EXPOSE 9103
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 CMD ["/usr/local/bin/runner", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/runner"]
CMD ["run"]
