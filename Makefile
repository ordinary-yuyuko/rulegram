GOVULNCHECK_VERSION := v1.11.0
COMPOSE ?= $(shell if docker compose version >/dev/null 2>&1; then echo "docker compose"; elif podman compose version >/dev/null 2>&1; then echo "podman compose"; fi)
COMPOSE_DEV := $(COMPOSE) -f deploy/compose.dev.yaml
DB ?= sqlite
PG ?=
IMAGE ?= rulegram:dev

export COMPOSE

.PHONY: dev valkey gen test test-integration audit build image

dev:
	PG=$(PG) scripts/dev.sh

valkey:
	mkdir -p data/valkey
	$(COMPOSE_DEV) up -d valkey

gen:
	go run ./cmd/rulegram openapi -o api/openapi.yaml
	pnpm -C web gen

test:
	go test ./...
	pnpm -C web test

test-integration:
ifeq ($(DB),postgres)
	mkdir -p data/valkey data/postgres
	$(COMPOSE_DEV) --profile pg up -d valkey postgres
	RULEGRAM_TEST_DB=postgres RULEGRAM_TEST_PG_DSN='postgres://rulegram:rulegram@127.0.0.1:5432/rulegram?sslmode=disable' go test -tags integration ./...
else ifeq ($(DB),sqlite)
	$(MAKE) valkey
	RULEGRAM_TEST_DB=sqlite go test -tags integration ./...
else
	$(error DB must be sqlite or postgres)
endif

audit:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	pnpm -C web audit --prod

build:
	pnpm -C web build
	CGO_ENABLED=1 go build -o bin/rulegram ./cmd/rulegram

image:
	$(firstword $(COMPOSE)) build -f deploy/Dockerfile -t $(IMAGE) .
