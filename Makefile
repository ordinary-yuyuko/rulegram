GOVULNCHECK_VERSION := v1.11.0
COMPOSE ?= $(shell if docker compose version >/dev/null 2>&1; then echo "docker compose"; elif podman compose version >/dev/null 2>&1; then echo "podman compose"; fi)
COMPOSE_DEV := $(COMPOSE) -f deploy/compose.dev.yaml
DB ?= sqlite
PG ?=
IMAGE ?= rulegram:dev

# 前端（web/vite.config.ts）、Go（internal/buildinfo）和镜像（deploy/Dockerfile）都从这几个变量取构建信息
RULEGRAM_BUILD_TAG ?= $(shell git describe --tags --exact-match HEAD 2>/dev/null)
RULEGRAM_BUILD_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null)
RULEGRAM_BUILD_COMMIT_TIME ?= $(shell TZ=UTC0 git show -s --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd HEAD 2>/dev/null)
RULEGRAM_BUILD_DIRTY ?= $(shell test -n "$$(git status --porcelain 2>/dev/null)" && echo true || echo false)
BUILDINFO := github.com/madousho-ai/rulegram/internal/buildinfo
LDFLAGS := -X $(BUILDINFO).tag=$(RULEGRAM_BUILD_TAG) -X $(BUILDINFO).commit=$(RULEGRAM_BUILD_COMMIT) -X $(BUILDINFO).commitTime=$(RULEGRAM_BUILD_COMMIT_TIME) -X $(BUILDINFO).dirty=$(RULEGRAM_BUILD_DIRTY)

export COMPOSE RULEGRAM_BUILD_TAG RULEGRAM_BUILD_COMMIT RULEGRAM_BUILD_COMMIT_TIME RULEGRAM_BUILD_DIRTY

.PHONY: dev valkey s3 gen test test-integration audit build image

dev:
	PG=$(PG) scripts/dev.sh

valkey:
	mkdir -p data/valkey
	$(COMPOSE_DEV) up -d valkey

s3:
	$(COMPOSE_DEV) --profile s3 up -d s3
	for i in $$(seq 1 60); do curl -s -o /dev/null http://127.0.0.1:8333/ && exit 0; sleep 1; done; echo "s3 did not start" >&2; exit 1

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
	$(MAKE) s3
	RULEGRAM_TEST_S3_ENDPOINT=http://127.0.0.1:8333 RULEGRAM_TEST_DB=postgres RULEGRAM_TEST_PG_DSN='postgres://rulegram:rulegram@127.0.0.1:5432/rulegram?sslmode=disable' go test -tags integration ./...
else ifeq ($(DB),sqlite)
	$(MAKE) valkey
	$(MAKE) s3
	RULEGRAM_TEST_S3_ENDPOINT=http://127.0.0.1:8333 RULEGRAM_TEST_DB=sqlite go test -tags integration ./...
else
	$(error DB must be sqlite or postgres)
endif

audit:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	pnpm -C web audit --prod

build:
	pnpm -C web build
	CGO_ENABLED=1 go build -ldflags "$(LDFLAGS)" -o bin/rulegram ./cmd/rulegram

image:
	$(firstword $(COMPOSE)) build -f deploy/Dockerfile \
		--build-arg RULEGRAM_BUILD_TAG --build-arg RULEGRAM_BUILD_COMMIT \
		--build-arg RULEGRAM_BUILD_COMMIT_TIME --build-arg RULEGRAM_BUILD_DIRTY \
		-t $(IMAGE) .
