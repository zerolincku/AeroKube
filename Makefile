.PHONY: run test test-race vet lint arch-lint verify test-integration test-integration-cache test-integration-pgmq test-integration-outbox test-integration-lock test-integration-rabbitmq sqlc migrate-up migrate-down pg-build dev-db dev-rabbitmq build init new-migration
.PHONY: test-integration-rbac
.DEFAULT_GOAL := build
.PHONY: web-install web-dev web-lint web-test web-verify web-build web-up build-embed-ui frontend-install frontend-dev frontend-verify frontend-build
.PHONY: ai-dev ai-build ai-test ai-dev-db

ai-dev-db: dev-db
	docker exec aero-kube-postgres psql -U postgres -tc "SELECT 1 FROM pg_database WHERE datname = 'aero_kube_ai'" | grep -q 1 || docker exec aero-kube-postgres psql -U postgres -c "CREATE DATABASE aero_kube_ai;"

ai-dev:
	cd ai-agent && go run ./cmd/ai-agent start

ai-build:
	cd ai-agent && go build -ldflags "$(LDFLAGS)" -o ../bin/ai-agent ./cmd/ai-agent

ai-test:
	cd ai-agent && go test ./...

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
RABBITMQ_URL ?= amqp://guest:guest@localhost:55672/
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
	@if [ -z "$(name)" ]; then echo "错误: 必须指定迁移名称，例如 make new-migration name=create_users"; exit 1; fi
	@mkdir -p db/migrations
	@num=$$(printf "%06d" $$(( $$(ls -1 db/migrations/*.up.sql 2>/dev/null | wc -l | tr -d ' ') + 1 ))); \
	up_file="db/migrations/$${num}_$(name).up.sql"; \
	down_file="db/migrations/$${num}_$(name).down.sql"; \
	touch "$$up_file" "$$down_file"; \
	echo "已创建迁移文件:"; \
	echo "  $$up_file"; \
	echo "  $$down_file"; \
	echo "注意: 请在 sqlc.yaml 中将 $$up_file 登记到 schema 列表中。"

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

test-integration: dev-db dev-rabbitmq
	AERO_KUBE_POSTGRES_CACHE_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_RBAC_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_PGMQ_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_LOCK_TEST_DSN="$(DATABASE_DSN)" \
	AERO_KUBE_RABBITMQ_TEST_URL="$(RABBITMQ_URL)" \
	go test -race -tags=integration ./... -count=1 -v

test-integration-cache: dev-db
	AERO_KUBE_POSTGRES_CACHE_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/cache -run '^TestPostgresCache' -count=1 -v

test-integration-rbac:
	AERO_KUBE_RBAC_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./internal/app -run RBAC -count=1 -v

test-integration-pgmq: dev-db
	AERO_KUBE_PGMQ_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/queue -run '^TestPostgresQueue' -count=1 -v

test-integration-outbox: dev-db
	AERO_KUBE_PGMQ_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/outbox -run '^TestPublisher' -count=1 -v

test-integration-lock: dev-db
	AERO_KUBE_LOCK_TEST_DSN="$(DATABASE_DSN)" go test -race -tags=integration ./pkg/lock -run '^(TestTxAdvisoryLocker|TestLeaseLocker)' -count=1 -v

test-integration-rabbitmq: dev-rabbitmq
	AERO_KUBE_RABBITMQ_TEST_URL="$(RABBITMQ_URL)" go test -race -tags=integration ./pkg/queue -run '^TestRabbitMQQueue' -count=1 -v

sqlc:
	sqlc generate

migrate-up:
	migrate -path db/migrations -database "$(DATABASE_DSN)" up

migrate-down:
	migrate -path db/migrations -database "$(DATABASE_DSN)" down 1

pg-build:
	docker build -f Dockerfile_pg_pgmq -t postgres-full:18-bookworm -t postgres-pgmq:18.1-bookworm-pgmq .

dev-db:
	docker compose up -d --wait postgres

dev-rabbitmq:
	docker compose up -d rabbitmq
	@for i in $$(seq 1 30); do \
		status=$$(docker inspect -f '{{.State.Health.Status}}' aero-kube-rabbitmq 2>/dev/null || true); \
		if [ "$$status" = "healthy" ]; then exit 0; fi; \
		sleep 1; \
	done; \
	echo "rabbitmq is not healthy"; \
	exit 1
