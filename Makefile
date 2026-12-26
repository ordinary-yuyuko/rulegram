GOVULNCHECK_VERSION := v1.11.0
GOLANGCI_LINT_VERSION := $(shell cat .golangci-lint-version)
# 下面带 $(shell) 又被 export 的变量都要用 := 在读入时算好、命令行和环境里已有就不算。写成 ?= 是递归展开，
# make 4.4 每起一个 shell 都要展开所有导出变量，于是 $(shell) 里又展开别的 $(shell)，PG=1 make dev 时 make 会段错误。
ifeq ($(origin COMPOSE),undefined)
COMPOSE := $(shell if docker compose version >/dev/null 2>&1; then echo "docker compose"; elif podman compose version >/dev/null 2>&1; then echo "podman compose"; fi)
endif
COMPOSE_DEV := $(COMPOSE) -f deploy/compose.dev.yaml
DB ?= sqlite
PG ?=
IMAGE ?= madoumaki:dev

# 前端（web/vite.config.ts）、Go（internal/buildinfo）和镜像（deploy/Dockerfile）都从这几个变量取构建信息
ifeq ($(origin MADOUMAKI_BUILD_TAG),undefined)
MADOUMAKI_BUILD_TAG := $(shell git describe --tags --exact-match HEAD 2>/dev/null)
endif
ifeq ($(origin MADOUMAKI_BUILD_COMMIT),undefined)
MADOUMAKI_BUILD_COMMIT := $(shell git rev-parse HEAD 2>/dev/null)
endif
ifeq ($(origin MADOUMAKI_BUILD_COMMIT_TIME),undefined)
MADOUMAKI_BUILD_COMMIT_TIME := $(shell TZ=UTC0 git show -s --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd HEAD 2>/dev/null)
endif
ifeq ($(origin MADOUMAKI_BUILD_DIRTY),undefined)
MADOUMAKI_BUILD_DIRTY := $(shell test -n "$$(git status --porcelain 2>/dev/null)" && echo true || echo false)
endif
BUILDINFO := github.com/madousho-ai/madoumaki/internal/buildinfo
LDFLAGS := -X $(BUILDINFO).tag=$(MADOUMAKI_BUILD_TAG) -X $(BUILDINFO).commit=$(MADOUMAKI_BUILD_COMMIT) -X $(BUILDINFO).commitTime=$(MADOUMAKI_BUILD_COMMIT_TIME) -X $(BUILDINFO).dirty=$(MADOUMAKI_BUILD_DIRTY)

export COMPOSE MADOUMAKI_BUILD_TAG MADOUMAKI_BUILD_COMMIT MADOUMAKI_BUILD_COMMIT_TIME MADOUMAKI_BUILD_DIRTY

.PHONY: dev valkey s3 gen test test-integration lint audit build image

dev:
	PG=$(PG) scripts/dev.sh

valkey:
	mkdir -p data/valkey
	$(COMPOSE_DEV) up -d valkey

s3:
	$(COMPOSE_DEV) --profile s3 up -d s3
	for i in $$(seq 1 60); do curl -s -o /dev/null http://127.0.0.1:8333/ && exit 0; sleep 1; done; echo "s3 did not start" >&2; exit 1

gen:
	go run ./cmd/madoumaki openapi -o api/openapi.yaml
	go run ./cmd/madoumaki reference -o docs/reference/data.json
	go run ./cmd/madoumaki static -o web/src/mock/static.gen.json
	pnpm -C web gen

test:
	go test ./...
	pnpm -C web test

test-integration:
ifeq ($(DB),postgres)
	mkdir -p data/valkey data/postgres
	$(COMPOSE_DEV) --profile pg up -d valkey postgres
	$(MAKE) s3
	MADOUMAKI_TEST_S3_ENDPOINT=http://127.0.0.1:8333 MADOUMAKI_TEST_DB=postgres MADOUMAKI_TEST_PG_DSN='postgres://madoumaki:madoumaki@127.0.0.1:5432/madoumaki?sslmode=disable' go test -tags integration ./...
else ifeq ($(DB),sqlite)
	$(MAKE) valkey
	$(MAKE) s3
	MADOUMAKI_TEST_S3_ENDPOINT=http://127.0.0.1:8333 MADOUMAKI_TEST_DB=sqlite go test -tags integration ./...
else
	$(error DB must be sqlite or postgres)
endif

lint:
	@golangci-lint version 2>/dev/null | grep -qF 'version $(GOLANGCI_LINT_VERSION:v%=%) ' || { echo 'golangci-lint $(GOLANGCI_LINT_VERSION) is required: curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b "$$(go env GOPATH)/bin" $(GOLANGCI_LINT_VERSION)' >&2; exit 1; }
	golangci-lint run ./...

audit:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	pnpm -C web audit --prod
	pnpm -C docs audit

build:
	pnpm -C web build
	CGO_ENABLED=1 go build -ldflags "$(LDFLAGS)" -o bin/madoumaki ./cmd/madoumaki

image:
	$(firstword $(COMPOSE)) build -f deploy/Dockerfile \
		--build-arg MADOUMAKI_BUILD_TAG --build-arg MADOUMAKI_BUILD_COMMIT \
		--build-arg MADOUMAKI_BUILD_COMMIT_TIME --build-arg MADOUMAKI_BUILD_DIRTY \
		-t $(IMAGE) .
