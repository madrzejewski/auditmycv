# AuditMyCV website.
#   dev    astro dev with hot reload, /api proxied to the Go API   (docker compose)
#   build  static build (astro check + astro build)
#   serve  Caddy: dist/ + /api, /r and /runner proxied to the API  (production)

FROM docker.io/library/node:24-slim AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

FROM deps AS dev
ENV ASTRO_TELEMETRY_DISABLED=1
EXPOSE 4321
CMD ["npm", "run", "dev"]

FROM deps AS build
ENV ASTRO_TELEMETRY_DISABLED=1
ARG SITE_URL=http://localhost:8083
# Donation and source-code links (empty: hidden), written into the pages.
ARG PUBLIC_DONATE_URL=
ARG PUBLIC_REPO_URL=https://github.com/madrzejewski/auditmycv
ENV SITE_URL=${SITE_URL} PUBLIC_DONATE_URL=${PUBLIC_DONATE_URL} PUBLIC_REPO_URL=${PUBLIC_REPO_URL}
COPY . .
RUN npm test && npm run build

FROM docker.io/library/caddy:2-alpine AS serve
COPY Caddyfile /etc/caddy/Caddyfile
COPY --from=build /app/dist /srv
ENV API_UPSTREAM=api:8080
EXPOSE 8080
