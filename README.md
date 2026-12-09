# AeroKube

English | [简体中文](./README-zh.md)

> Cloud-native multi-cluster container management platform — sister platform to `aero-cloud`.

`AeroKube` is a lightweight, enterprise-ready Kubernetes & container management platform built for private and hybrid clouds. It inherits `aero-cloud`'s engineering discipline and dual-mode UI delivery while adopting the latest `go-template` and `react-template` foundations: Go 1.27, Gin, `pgx/v5`, `sqlc`, PostgreSQL 18 + `PGMQ`, distributed locks, server-verified RBAC & audit logging, and a modern React 19.3 + Vite 8 + Tailwind CSS 4 console.

## Key Capabilities

- **Clean Go Control Plane**: Built with `Go 1.27`, `Gin`, `pgx/v5`, `sqlc`, and `golang-migrate`, strictly enforced by `.go-arch-lint.yml`.
- **Enterprise RBAC & Audit Logging**: Server-side opaque Bearer sessions, fine-grained permission guards, optimistic concurrency (`version`), login lockout protection, and full audit trails, plus a dedicated `Token` channel convention for cluster agents.
- **Built-in Async Runtime Primitives**: PostgreSQL-backed TTL cache (`pkg/cache`), advisory & lease locks (`pkg/lock`), `PGMQ` task queues & topic pub/sub (`pkg/queue`), and transactional outbox (`pkg/outbox`), with optional Redis and RabbitMQ providers.
- **Dual-Mode Web Console (`web/`)**: Powered by `React 19.3`, `TypeScript 6`, `Vite 8`, `Tailwind CSS 4`, and `Radix UI` with `en` / `zh-CN` i18n, dark mode, and `Cmd/Ctrl + K` command palette. Deploy standalone via Caddy (`make web-up`) or embedded into a single Go binary (`make build-embed-ui`).

## Prerequisites

- Go `1.27.0+`
- Node.js `>= 20.19.0` and `pnpm 10.18.1`
- Docker & Docker Compose

## Quick Start

```bash
# 1. Start PostgreSQL (with PGMQ) and prepare config
cp configs/config.yaml.example config.yaml
make dev-db

# 2. Bootstrap initial administrator (password: 12-72 bytes)
read -r -s APP_BOOTSTRAP_PASSWORD
export APP_BOOTSTRAP_PASSWORD
go run ./cmd/server bootstrap-admin -c config.yaml -username admin
unset APP_BOOTSTRAP_PASSWORD

# 3. Run control-plane server (:8090 by default via config.yaml.example)
make run

# 4. Run web console in another terminal
make web-install
make web-dev
```

## Common Commands

```bash
make build                 # Build bin/server
make build-embed-ui        # Build web assets and embed into bin/server
make test                  # Run go-arch-lint + Go unit tests
make verify                # Full backend quality gate (arch-lint, race, vet, golangci-lint, govulncheck)
make web-verify            # Full frontend quality gate (lint + test + build)
make new-migration name=xx # Create paired up/down SQL migrations in db/migrations
make sqlc                  # Regenerate sqlc code from db/queries/*.sql
```

## Documentation

- [AI Collaboration Entry (`AGENTS.md`)](./AGENTS.md)
- [Backend Developer Manual (ZH)](./docs/ai/后端开发规范与手册.md)
- [Frontend Developer Manual (ZH)](./docs/ai/前端开发规范与手册.md)
- [RBAC API & Operations (ZH)](./docs/RBAC接口与运维.md)

## Core API Index

See [http/rbac.http](./http/rbac.http), [http/clusters.http](./http/clusters.http), [http/workloads.http](./http/workloads.http), and [http/resources.http](./http/resources.http):

- **Role Cluster & Namespace Data Scopes** (`rbac.roles.read` / `rbac.roles.write`)
  - `GET / PUT /api/v1/rbac/roles/:roleId/cluster-scopes` (configure per-cluster / per-namespace `read` or `write` whitelist rules; empty = unrestricted, `superadmin` always unrestricted)
- **Clusters, Nodes & Live Metrics** (`clusters.read` / `clusters.write`)
  - `POST /api/v1/clusters/test-connection`
  - `GET / POST /api/v1/clusters` · `GET / PATCH / DELETE /api/v1/clusters/:clusterId`
  - `PUT /api/v1/clusters/:clusterId/credential` · `POST /api/v1/clusters/:clusterId/sync`
  - `GET /api/v1/clusters/:clusterId/nodes` · `GET /api/v1/clusters/:clusterId/nodes/:nodeName` · `GET /api/v1/clusters/:clusterId/metrics/nodes`
  - `PUT /api/v1/clusters/:clusterId/nodes/:nodeName/cordon` · `POST .../drain` · `PATCH .../metadata`
  - `GET / DELETE /api/v1/clusters/:clusterId/nodes/:nodeName/ssh/profile` · `WS GET .../ssh` · `GET .../ssh/files` · `POST .../ssh/files/upload` · `GET .../ssh/files/download`
  - `POST /api/v1/auth/ws-ticket` (one-time WebSocket ticket for Node WebSSH, Pod Exec, Pod Live Logs)
- **Native Namespaces & Quotas** (`namespaces.read` / `namespaces.write`)
  - `GET / POST /api/v1/clusters/:clusterId/namespaces`
  - `GET / PATCH / DELETE /api/v1/clusters/:clusterId/namespaces/:name` · `PUT .../quota`
- **Workloads, Pods, Diagnostics & Apply YAML** (`workloads.read` / `workloads.write`)
  - `POST /api/v1/clusters/:clusterId/apply-yaml` (multi-document dry-run & apply, also powers the visual creation wizard)
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/workloads/:kind` · `GET / GET .../topology / PUT .../yaml / DELETE .../:resourceName`
  - `PUT .../scale` · `POST .../restart` · `POST .../trigger` · `PUT .../suspend` · `GET .../revisions` · `POST .../rollback`
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/pods` · `GET / GET .../topology / DELETE .../:podName` · `GET .../metrics/pods`
  - `GET .../:podName/logs` · `WS GET .../:podName/logs/stream` · `WS GET .../:podName/exec` · `GET .../:podName/files` · `POST .../files/upload` · `GET .../files/download` · `GET .../events`
- **Network, Config, Storage & CRDs** (`resources.read` / `resources.write` / `resources.secrets.read` / `resources.secrets.write`)
  - `services` / `ingresses` / `pvcs` / `storageclasses`: list, detail, apply YAML, delete
  - **Gateway API** (`gateway.networking.k8s.io` `v1` / `v1beta1`, e.g., Envoy Gateway): `GET .../gateway-api/status`, `gatewayclasses`, `gateways`, `httproutes` list, detail, apply YAML, delete
  - `configmaps` / `secrets`: list, detail, `PUT .../data`, apply YAML, delete; Secrets support masked read & audited `POST .../reveal`
  - `GET /api/v1/clusters/:clusterId/crds` · `GET .../:crdName/objects` · `GET / GET .../topology / PUT .../yaml / DELETE .../:objectName`
- **Privileged Terminal & File Transfer Guards** (`nodes.ssh` / `pods.exec`)
  - Node WebSSH (with HostKey TOFU fingerprint verification) and host file transfer require `nodes.ssh`; Pod Web Terminal and container file transfer require `pods.exec`
- **Async Task Center** (`clusters.read` / `clusters.write` / `workloads.write`, see [http/tasks.http](./http/tasks.http))
  - `GET /api/v1/tasks` · `GET /api/v1/tasks/:taskId`: paginated async task list & execution detail
  - `POST /api/v1/tasks/node-drain` · `POST /api/v1/tasks/apply-yaml` · `POST /api/v1/tasks/cluster-sync`: enqueue long-running ops via PGMQ/RabbitMQ (`202 Accepted` with `task_id`)
- **Platform MCP & Built-in AI Autonomous Ops Agent** (`ai.use` / `ai.config.write`, see [http/ai.http](./http/ai.http))
  - `POST /api/v1/mcp`: Streamable HTTP MCP server with per-user RBAC tool filtering, MCP `ToolAnnotations` risk levels, and AI audit tagging (`execution_source=ai` with AI badge in Audit Logs)
  - Integrated in-process AI agent inside `cmd/server` (unified PostgreSQL schema, trimmed Google ADK-Go runtime, OpenAI-compatible LLM adapter, direct in-process MCP execution): provides `/api/v1/ai/runtime`, `/api/v1/ai/sessions`, background async `/runs` & SSE `/events`, inline chat approval cards (`read_only` / `approval` / `full`), and System Settings model/policy management
