#!/bin/sh
# Runs once, when the container is created: Go tools, the website's
# dependencies and a .env with random keys.
set -eu
go install honnef.co/go/tools/cmd/staticcheck@latest
go install golang.org/x/vuln/cmd/govulncheck@latest
(cd backend && go mod download)
(cd web && npm ci)
make env
