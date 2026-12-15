# AuditMyCV. `make help` lists the targets.
.PHONY: help env keys analyzer test test-sandbox test-security web up down dev dev-down dev-api dev-worker dev-runner dev-web images push release-engine

help:
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

env: ## create .env (if missing) and fill empty IP_HASH_KEY / STORAGE_KEY
	@test -f .env || cp .env.example .env
	@grep -q '^IP_HASH_KEY=.' .env || sed -i "s|^IP_HASH_KEY=.*|IP_HASH_KEY=$$(openssl rand -base64 32)|" .env
	@grep -q '^STORAGE_KEY=.' .env || sed -i "s|^STORAGE_KEY=.*|STORAGE_KEY=$$(openssl rand -base64 32)|" .env
	@grep -q '^RUNNER_REGISTRATION_TOKEN=' .env || echo "RUNNER_REGISTRATION_TOKEN=" >> .env
	@grep -q '^RUNNER_REGISTRATION_TOKEN=.' .env || sed -i "s|^RUNNER_REGISTRATION_TOKEN=.*|RUNNER_REGISTRATION_TOKEN=$$(openssl rand -hex 32)|" .env

keys: ## print random IP_HASH_KEY and STORAGE_KEY
	@echo IP_HASH_KEY=$$(openssl rand -base64 32); echo STORAGE_KEY=$$(openssl rand -base64 32)

ENGINE_VERSION := $(shell cat analyzer/VERSION)

analyzer: ## build the analysis engine image (atscan-analyzer:<analyzer/VERSION>)
	docker build -f analyzer/Dockerfile --target engine --label "org.opencontainers.image.source=$$SOURCE_URL" --build-arg "ENGINE_VERSION=$$ENGINE_VERSION" \
		-t "atscan-analyzer:$$ENGINE_VERSION" -t atscan-analyzer:latest .

test: ## unit tests: Go (vet + tests) and the analyzer's Python rules
	cd backend && go vet ./... && go test ./...
	cd analyzer && python3 test_rules.py
	cd analyzer && python3 test_concurrent.py
	python3 tests/test_release.py

test-sandbox: analyzer ## sandbox integration test on a real CV: make test-sandbox PDF=path/to/cv.pdf
	@test -f "$(PDF)" || { echo "usage: make test-sandbox PDF=path/to/cv.pdf"; exit 1; }
	cd backend && ATSCAN_DOCKER_IT=1 ATSCAN_TEST_PDF=$(abspath $(PDF)) go test ./internal/sandbox -run Docker -v

test-security: ## OWASP attack tests against the local stack (docker compose up first; see tests/security)
	cd tests/security && export COMPOSE_FILE=compose.dev.yaml && python3 test_access.py && python3 test_admin.py && python3 test_attacks.py

web: ## build the website (astro check + astro build) into web/dist, in a container
	docker build --target build -t atscan-web-build ./web

up: ## self-hosted service on http://localhost:8080 (compose.yaml: nothing to prepare)
	docker compose up -d --build

down: ## stop the self-hosted service (data kept in volumes)
	docker compose down

DEV := docker compose -f compose.dev.yaml

dev: env analyzer ## development stack (compose.dev.yaml): hot reload on :8083, docker sandbox driver
	$(DEV) up --build

dev-down:
	$(DEV) down

dev-api: ## API on :8080 (needs DATABASE_URL and keys in the environment)
	cd backend && go run ./cmd/api

dev-worker: ## control worker (AI, housekeeping)
	cd backend && go run ./cmd/worker

dev-runner: ## a local runner (RUNNER_API_URL, RUNNER_TOKEN_FILE; register first: go run ./cmd/runner register)
	cd backend && RUNNER_IMAGES=atscan-analyzer:$(ENGINE_VERSION) go run ./cmd/runner run

dev-web: ## Astro dev server on :8083 (docker compose), /api proxied to the API
	$(DEV) up -d --build web

# --- release -------------------------------------------------------------------
# App images (api, worker, runner) share VERSION; the engine image has its own
# version (analyzer/VERSION). Deploy by setting atscan_version / atscan_engines
# in the Ansible inventory, never "latest".
ifeq ($(origin VERSION),undefined)
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
endif
REGISTRY ?= ghcr.io/madrzejewski
SOURCE_URL ?= https://github.com/madrzejewski/auditmycv
# The site's canonical URLs, sitemap and Open Graph links are written at build time.
SITE_URL ?= https://auditmycv.com
PUBLIC_DONATE_URL ?=
PUBLIC_REPO_URL ?= https://github.com/madrzejewski/auditmycv

# Keep release settings as literal arguments when they cross Make and the shell.
override export VERSION := $(value VERSION)
override export SOURCE_URL := $(value SOURCE_URL)
override export REGISTRY := $(value REGISTRY)
override export SITE_URL := $(value SITE_URL)
override export PUBLIC_DONATE_URL := $(value PUBLIC_DONATE_URL)
override export PUBLIC_REPO_URL := $(value PUBLIC_REPO_URL)
override export ENGINE_VERSION := $(value ENGINE_VERSION)

images: ## build the api, worker, runner and web images, tagged $(REGISTRY)/...:$(VERSION)
	for t in api worker runner; do \
		docker build --target "$$t" --label "org.opencontainers.image.source=$$SOURCE_URL" --build-arg "VERSION=$$VERSION" -t "$$REGISTRY/atscan-$$t:$$VERSION" . || exit 1; \
	done
	docker build --target serve --label "org.opencontainers.image.source=$$SOURCE_URL" --build-arg "SITE_URL=$$SITE_URL" --build-arg "PUBLIC_DONATE_URL=$$PUBLIC_DONATE_URL" \
		--build-arg "PUBLIC_REPO_URL=$$PUBLIC_REPO_URL" -t "$$REGISTRY/atscan-web:$$VERSION" ./web

push: images ## push the app images
	for t in api worker runner web; do docker push "$$REGISTRY/atscan-$$t:$$VERSION" || exit 1; done

release-engine: analyzer ## push the engine image; refuses to overwrite a published version
	@state=$$(sh scripts/release/engine-tag-state.sh "$$REGISTRY/atscan-analyzer:$$ENGINE_VERSION") || exit 1; \
	if [ "$$state" = present ]; then \
		echo "engine $$ENGINE_VERSION already published: bump analyzer/VERSION (reports must stay traceable)"; exit 1; fi
	docker tag "atscan-analyzer:$$ENGINE_VERSION" "$$REGISTRY/atscan-analyzer:$$ENGINE_VERSION"
	docker push "$$REGISTRY/atscan-analyzer:$$ENGINE_VERSION"
	@echo "next: add $$ENGINE_VERSION to atscan_engines, then ansible-playbook playbooks/release-engine.yml -e engine_version=$$ENGINE_VERSION"
