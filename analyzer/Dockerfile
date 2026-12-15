# atscan-analyzer: the image run in the sandbox, once per PDF.
#
# Build from the repository root:
#   docker build -f analyzer/Dockerfile --target engine -t atscan-analyzer .
#
# Minimal on purpose: Python, poppler-utils, the two Python extractors and
# Apache Tika (on a headless JRE).
# No shell utilities beyond what Debian slim ships, no compiler, no network
# tools, runs as nobody.
# Apache Tika (a fourth extractor), checked against the SHA-512 published
# by Apache. 3.x ships tika-app as one self-contained jar (4.x as a zip).
# The all-in-one image (target standalone) starts from the engine built
# here, or from an existing engine image: --build-arg ENGINE_BASE=atscan-analyzer:2.2.2
ARG ENGINE_BASE=engine

FROM docker.io/library/debian:trixie-slim AS tika
ARG TIKA_VERSION=3.4.0
ARG TIKA_SHA512=023e7cd72f8e07a44e8dd49a168b5ae44ad9eaf1d4178319803c35057becad7b21f3cbcb35df5f7f5df1e111322c7a3bab077d122e5790d0c4ff7d6a30857e81
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
 && curl -fsSL --retry 3 -o /tika-app.jar "https://downloads.apache.org/tika/${TIKA_VERSION}/tika-app-${TIKA_VERSION}.jar" \
 && echo "${TIKA_SHA512}  /tika-app.jar" | sha512sum -c -

# OpenResume's parser (AGPL-3.0, unmodified, pinned commit) bundled for Node:
# a separate program, see openresume-adapter/README.md.
FROM docker.io/library/node:24-trixie-slim AS openresume
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
COPY openresume-adapter /adapter
RUN /adapter/build.sh /out

# The runner binary, for the all-in-one image below (self-hosting).
FROM docker.io/library/golang:1.27 AS runnerbin
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X atscan/internal/metrics.Version=${VERSION}" -o /runner ./cmd/runner

# The engine: what runs in the sandbox, once per PDF (the target of make
# analyzer and of the release).
FROM docker.io/library/debian:trixie-slim AS engine

RUN apt-get update \
 && apt-get install -y --no-install-recommends python3 python3-venv poppler-utils openjdk-21-jre-headless libatomic1 \
 && rm -rf /var/lib/apt/lists/* /usr/share/doc /usr/share/man
COPY --from=tika /tika-app.jar /opt/tika/tika-app.jar
COPY --from=openresume /usr/local/bin/node /usr/bin/node
COPY --from=openresume /out /opt/openresume

# Pinned: an extractor that changes version can change the text it extracts.
RUN python3 -m venv /opt/venv \
 && /opt/venv/bin/pip install --no-cache-dir pdfminer.six==20260107 pypdf==7.2.0 \
 && find /opt/venv -name '__pycache__' -prune -exec rm -rf {} +

COPY analyzer/atscheck /opt/atscan/atscheck
COPY analyzer/atscan_analyzer.py analyzer/cvprofile.py analyzer/advice.py analyzer/atsregex.py \
     analyzer/codes.py analyzer/VERSION /opt/atscan/

# Compile once at build time: the root file system is read-only at run time.
# Then the engine manifest: its version and every tool's exact version.
COPY analyzer/manifest.py /tmp/manifest.py
RUN /opt/venv/bin/python -m compileall -q /opt/atscan \
 && /opt/venv/bin/python /tmp/manifest.py /opt/atscan && rm /tmp/manifest.py

# The engine version as an image label: runners read it to know what they can run.
# It must match analyzer/VERSION (make analyzer passes it).
ARG ENGINE_VERSION=dev
RUN test "$ENGINE_VERSION" = dev || test "$ENGINE_VERSION" = "$(cat /opt/atscan/VERSION)"
LABEL org.atscan.engine.version=$ENGINE_VERSION

ENV PATH=/opt/venv/bin:/usr/bin:/bin \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    HOME=/tmp
USER 65534:65534
WORKDIR /tmp
# atscheck is found next to the script (/opt/atscan, root-owned, read-only).
ENTRYPOINT ["/opt/venv/bin/python3", "-B", "/opt/atscan/atscan_analyzer.py"]

# All-in-one image for self-hosting (docker compose up): the engine plus the
# runner, which starts the analyzer as a child process ("process" driver).
# No Docker socket, no micro-VM: the analyzer's own limits (extractors in
# capped child processes, global deadline) and this container's limits are
# the only protection. For one's own CVs; a public service uses the
# sandboxed drivers (see ansible/).
FROM ${ENGINE_BASE} AS standalone
COPY --from=runnerbin /runner /usr/local/bin/runner
# The registration helper writes the local runner token with this UID (0600).
USER 0:0
RUN mkdir -p /var/lib/atscan-runner && chown 65532:65532 /var/lib/atscan-runner
USER 65532:65532
ENV SANDBOX_DRIVER=process \
    RUNNER_TOKEN_FILE=/var/lib/atscan-runner/runner.json \
    RUNNER_VERSION_FILE=/opt/atscan/VERSION
EXPOSE 9103
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 CMD ["/usr/local/bin/runner", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/runner"]
CMD ["start"]
