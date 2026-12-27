.PHONY: run test test-race vet lint arch-lint verify test-integration test-integration-cache test-integration-lock migrate-up migrate-down dev-db build init new-migration
.PHONY: test-integration-rbac
.DEFAULT_GOAL := build
.PHONY: web-install web-dev web-lint web-test web-verify web-build web-up build-embed-ui frontend-install frontend-dev frontend-verify frontend-build

web-install frontend-install:
	cd web && pnpm install --frozen-lockfile

web-dev frontend-dev:
	cd web && pnpm dev

web-lint:
	cd web && pnpm lint

web-test:
	cd web && pnpm test

web-verify frontend-verify:
	cd web && pnpm lint && pnpm test && pnpm build

web-build frontend-build:
	cd web && pnpm build

web-up:
	docker compose --profile web up --build -d

DATABASE_DSN ?= postgres://postgres:postgres@localhost:55432/aero_kube?sslmode=disable
GO_TOOLCHAIN ?= go1.27.4
GOLANGCI_LINT_VERSION ?= v2.15.0
GOVULNCHECK_VERSION ?= v1.7.0

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
BUILD_TIME ?= $(shell date -u +'%Y-%m-%dT%H:%M:%SZ')
LDFLAGS := -s -w -X 'main.Version=$(VERSION)' -X 'main.Commit=$(COMMIT)' -X 'main.BuildTime=$(BUILD_TIME)'

build:
	go build -ldflags "$(LDFLAGS)" -o bin/server ./cmd/server

build-embed-ui: web-build
	rm -rf internal/webui/dist/*
	cp -R web/dist/. internal/webui/dist/
	go build -tags embed_ui -ldflags "$(LDFLAGS)" -o bin/server ./cmd/server

init:
	@if [ -z "$(MODULE)" ]; then echo "错误: 必须指定 MODULE，例如 make init MODULE=github.com/myorg/myservice APP_NAME=myservice"; exit 1; fi
	./scripts/init-project.sh "$(MODULE)" "$(APP_NAME)"

new-migration:
	@if [ -z "$(name)" ]; then echo "错误: 必须指定迁移名称，例如 make new-migration name=create_users DRIVER=sqlite"; exit 1; fi
	@driver="$${DRIVER:-sqlite}"; \
	dir="db/migrations/$${driver}"; \
	mkdir -p "$$dir"; \
	num=$$(printf "%06d" $$(( $$(ls -1 "$$dir"/*.up.sql 2>/dev/null | wc -l | tr -d ' ') + 1 ))); \
	up_file="$${dir}/$${num}_$(name).up.sql"; \
	down_file="$${dir}/$${num}_$(name).down.sql"; \
	touch "$$up_file" "$$down_file"; \
	echo "已创建迁移文件:"; \
	echo "  $$up_file"; \
	echo "  $$down_file"; \
	echo "提示: 若需双驱动兼容，请同步维护 db/migrations/postgres 与 db/migrations/sqlite。"

run:
	go run ./cmd/server start

test: arch-lint
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

lint:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

arch-lint:
	@command -v go-arch-lint >/dev/null || { echo "go-arch-lint 未安装：go install github.com/fe3dback/go-arch-lint@latest"; exit 1; }
	go-arch-lint check

verify: arch-lint
	go mod verify
	go mod tidy -diff
	go test -tags=integration ./... -run '^$$'
	go test -race ./...
	go vet ./...
	$(MAKE) lint
	GOTOOLCHAIN=$(GO_TOOLCHAIN) go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

test-integration: dev-db
	AERO_KUBE_POSTGRES_CACHE_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_RBAC_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_LOCK_TEST_DSN="$(DATABASE_DSN)" \
	go test -race -tags=integration ./... -count=1 -v

test-integration-cache: dev-db
	AERO_KUBE_POSTGRES_CACHE_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/cache -run '^TestPostgresCache' -count=1 -v

test-integration-rbac:
	AERO_KUBE_RBAC_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./internal/app -run RBAC -count=1 -v

test-integration-lock: dev-db
	AERO_KUBE_LOCK_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/lock -run '^(TestTxAdvisoryLocker|TestLeaseLocker)' -count=1 -v

migrate-up:
	migrate -path db/migrations/postgres -database "$(DATABASE_DSN)" up

migrate-down:
	migrate -path db/migrations/postgres -database "$(DATABASE_DSN)" down 1

dev-db:
	docker compose up -d --wait postgres
