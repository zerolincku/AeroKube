# AeroKube

English | [简体中文](./README-zh.md)

> Cloud-native multi-cluster Kubernetes & heterogeneous GPU container management platform — sister platform to `aero-cloud`.

`AeroKube` is a lightweight, enterprise-ready Kubernetes & container management platform built for private and hybrid clouds. Built on `Go 1.27`, `Gin`, `pgx/v5`, `sqlc`, `PostgreSQL 18 + PGMQ`, and a `React 19.3 + Vite 8 + Tailwind CSS 4` console, it delivers multi-cluster lifecycle management, heterogeneous GPU/accelerator observability, server-verified RBAC with cluster/namespace data scopes, an in-process AI Autonomous Ops Agent powered by a 78-tool MCP server, and dual-mode UI delivery (Caddy container or single Go binary).

![AeroKube Platform Overview](./docs/screenshots/overview.png)

## Key Capabilities

- **Multi-Cluster & Full Kubernetes Lifecycle**: Manage Clusters (AES-256-GCM encrypted KubeConfig, diagnostics, events), Nodes (WebSSH with HostKey TOFU, host file browser, cordon/drain preflight), Namespaces (ResourceQuotas, LimitRanges, PSA), Workloads & Pods (Web Terminal, live log streaming, ephemeral debug containers, port-forward, topology graph, visual creation wizard & multi-doc YAML apply), Network & Gateway API, Storage & VolumeSnapshots, K8s RBAC, Governance Webhooks, Helm Releases, and CRDs.
- **Heterogeneous GPU & Accelerator Observability**: Persisted 48+ extended resource catalog (NVIDIA, AMD, Ascend, HAMi vGPU, RDMA, SR-IOV, Multus, Hugepages, etc.) surfaced end-to-end across Node Blade slot matrices, Workload GPU pools, Pod allocations, and Namespace quotas.
- **Built-in AI Autonomous Ops & MCP Server**: Streamable HTTP MCP Server (`/api/v1/mcp`) exposing 78 RBAC-scoped operational tools with risk annotations, paired with an in-process AI Ops Agent supporting one-click read-only diagnosis, SSE streaming runs, inline write approvals, and AI audit tagging.
- **Clean Go Control Plane & Native Async Primitives**: Enforced by `.go-arch-lint.yml`, featuring server-side opaque Bearer sessions, cluster/namespace data-scope RBAC, login lockout & audit logs, plus PostgreSQL-backed TTL cache (`pkg/cache`), distributed locks (`pkg/lock`), `PGMQ` queues (`pkg/queue`), and transactional outbox (`pkg/outbox`) with optional Redis / RabbitMQ providers.
- **Precision Web Console (`web/`)**: Top-nav Pearl (Light) & Obsidian (Dark) precision UI with global cluster/namespace scope bar, `en` / `zh-CN` i18n, `Cmd/Ctrl + K` command palette, and server-side sorting. Deploy standalone via Caddy (`make web-up`) or embedded into a single Go binary (`make build-embed-ui`).

## Screenshots

| Workloads & GPU Pool Telemetry | Nodes Blade View & Accelerator Slot Matrix |
| :---: | :---: |
| ![Deployments](./docs/screenshots/deployments.png) | ![Nodes Blade View](./docs/screenshots/nodes.png) |

| Pods & Diagnostics | Built-in AI Ops Assistant |
| :---: | :---: |
| ![Pods & Diagnostics](./docs/screenshots/pods.png) | ![AI Ops Assistant](./docs/screenshots/ai-ops.png) |

| Obsidian Dark Mode | Minimalist Console Sign-in |
| :---: | :---: |
| ![Obsidian Dark Mode](./docs/screenshots/deployments-dark.png) | ![Console Sign-in](./docs/screenshots/login.png) |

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

See [http/rbac.http](./http/rbac.http), [http/clusters.http](./http/clusters.http), [http/workloads.http](./http/workloads.http), [http/resources.http](./http/resources.http), [http/governance.http](./http/governance.http), and [http/resource-catalog.http](./http/resource-catalog.http):

- **Role Cluster & Namespace Data Scopes** (`rbac.roles.read` / `rbac.roles.write`)
  - `GET / PUT /api/v1/rbac/roles/:roleId/cluster-scopes` (configure per-cluster / per-namespace `read` or `write` whitelist rules; empty = unrestricted, `superadmin` always unrestricted)
- **Clusters, Diagnostics, Events, Nodes & Live Metrics** (`clusters.read` / `clusters.write`)
  - `POST /api/v1/clusters/test-connection`
  - `GET / POST /api/v1/clusters` · `GET / PATCH / DELETE /api/v1/clusters/:clusterId`
  - `PUT /api/v1/clusters/:clusterId/credential` · `POST /api/v1/clusters/:clusterId/sync`
  - `GET /api/v1/clusters/:clusterId/diagnostics` (APIServer `/readyz?verbose`, TLS cert expiry countdown, CoreDNS/MetricsServer/GatewayAPI/StorageClass checks, kubelet version skew, capacity & oversubscription)
  - `GET /api/v1/clusters/:clusterId/events` (cluster-wide multi-namespace Events Center with kind/type/search filters)
  - `GET /api/v1/clusters/:clusterId/nodes` · `GET /api/v1/clusters/:clusterId/nodes/:nodeName` (includes kubelet-reported `Node.status.images`, extended GPU/hugepages, attached volumes, addresses) · `GET /api/v1/clusters/:clusterId/metrics/nodes`
  - `GET .../nodes/:nodeName/events` · `GET .../drain-preview` (PDB & pod preflight) · `PUT .../nodes/:nodeName/yaml` (supports `?dry_run=true`)
  - `PUT /api/v1/clusters/:clusterId/nodes/:nodeName/cordon` · `POST .../drain` · `PATCH .../metadata` (labels, annotations & taints)
  - `GET / DELETE /api/v1/clusters/:clusterId/nodes/:nodeName/ssh/profile` · `POST .../ssh/reset-host-key` (TOFU fingerprint) · `WS GET .../ssh` · Host file ops (`GET .../ssh/files`, `read`, `upload`, `download`, `archive`, `mkdir`, `rename`, `write`, `DELETE`)
  - `POST /api/v1/auth/ws-ticket` (one-time WebSocket ticket for Node WebSSH, Pod Exec, Pod Live Logs, Port-Forward)
- **Native Namespaces, Quotas & PSA** (`namespaces.read` / `namespaces.write`)
  - `GET / POST /api/v1/clusters/:clusterId/namespaces`
  - `GET / PATCH / DELETE /api/v1/clusters/:clusterId/namespaces/:name` (full LimitRanges, extended ResourceQuotas, Finalizers/Conditions & Pod Security Admission labels)
  - `GET .../summary` · `PUT .../yaml` (supports `?dry_run=true`) · `PUT .../psa` · `PUT .../quota`
- **Workloads, Pods, Diagnostics & Apply YAML** (`workloads.read` / `workloads.write`, with per-GVK RBAC on `apply-yaml`)
  - `POST /api/v1/clusters/:clusterId/apply-yaml` (multi-document dry-run & apply enforced per GVK permission, also powers the visual creation wizard)
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/workloads/:kind` · `GET / GET .../topology / PUT .../yaml (dry_run) / DELETE .../:resourceName`
  - `GET .../pods` · `GET .../events` · `GET .../logs` · `GET .../cronjobs/:name/jobs` · `PATCH .../quick-update` · `POST .../jobs/:name/rerun` · `POST .../namespaces/:name/jobs/cleanup`
  - `PUT .../scale` · `POST .../restart` · `POST .../trigger` · `PUT .../suspend` · `GET .../revisions` · `POST .../rollback` (Deployments, StatefulSets & DaemonSets)
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/pods` · `GET / GET .../topology / DELETE .../:podName` (`?force=true`) · `POST .../evict` · `POST .../force-delete` · `GET .../metrics/pods`
  - `GET .../:podName/logs` · `GET .../logs/download` · `WS GET .../:podName/logs/stream` · `WS GET .../:podName/exec` · `POST .../ephemeral-containers` · `WS GET .../port-forward` · `POST .../port-forward/http` · Container file ops (`files`, `read`, `upload`, `download`, `archive`, `mkdir`, `rename`, `write`, `DELETE`) · `GET .../events`
- **Autoscaling, Availability, Network, Config, Storage, K8s RBAC, Governance, Helm & CRDs** (`resources.read/write`, `workloads.read/write`, `clusters.read/write`, `resources.secrets.read/write`)
  - **Global Server-Side Sorting**: All paginated cluster/namespace/workload/pod/event/resource/CRD/Helm list APIs support `sort_by` and `sort_order` (`asc` / `desc`) query parameters sorted globally before pagination
  - **Dry-Run Support**: All `PUT .../yaml` endpoints support both `?dry_run=true` query parameter and `{ "dry_run": true }` body field
  - `services` / `ingresses` / `networkpolicies` / `ingressclasses` / `endpointslices` (read-only): list, detail, `PUT .../yaml`, delete
  - **Autoscaling & Availability**: `hpas`, `pdbs`, `replicasets` CRUD + `PUT .../yaml`
  - **Storage Extended**: `pvcs` (plus `POST .../resize`), `storageclasses` (plus `POST .../set-default`), `pvs`, `volumesnapshots` (`GET .../volumesnapshot/status`), `volumesnapshotclasses`, `csidrivers`
  - **Gateway API** (`gateway.networking.k8s.io` `v1` / `v1beta1`, e.g., Envoy Gateway): `GET .../gateway-api/status`, `gatewayclasses`, `gateways`, `httproutes`, `grpcroutes`, `tcproutes`, `tlsroutes`, `referencegrants`, `backendtlspolicies` CRUD
  - `configmaps` / `secrets`: list, detail, `GET .../references`, `PUT .../data` (including binary keys), `PUT .../yaml`, delete; Secrets support masked read, X.509/Docker inspection & audited `POST .../reveal`
  - **K8s RBAC & Governance**: `serviceaccounts`, `roles`, `clusterroles`, `rolebindings`, `clusterrolebindings`, `resourcequotas`, `limitranges`, `priorityclasses`, `runtimeclasses`, `leases` (read/delete), `mutatingwebhookconfigurations`, `validatingwebhookconfigurations`
  - **Helm Releases**: `GET .../helm-releases`, `GET .../:releaseName` (values, chart defaults, rendered manifest, managed resources), `GET .../history`, `POST .../rollback`, `DELETE .../:releaseName`
  - `GET /api/v1/clusters/:clusterId/crds` · `GET / DELETE .../:crdName` (Schema & Printer Columns) · `GET .../:crdName/objects` · `GET / GET .../topology / PUT .../yaml / DELETE .../:objectName`
- **Privileged Terminal, Debug & File Transfer Guards** (`nodes.ssh` / `pods.exec`)
  - Node WebSSH (with HostKey TOFU fingerprint verification) and host file ops require `nodes.ssh`; Pod Web Terminal, ephemeral debug containers, port-forward, and container file ops require `pods.exec`
- **Async Task Center** (`clusters.read` / `clusters.write` / per-GVK `apply-yaml`, see [http/tasks.http](./http/tasks.http))
  - `GET /api/v1/tasks` · `GET /api/v1/tasks/:taskId`: paginated async task list & execution detail
  - `POST /api/v1/tasks/node-drain` · `POST /api/v1/tasks/apply-yaml` (enforces per-GVK RBAC across YAML documents) · `POST /api/v1/tasks/cluster-sync`: enqueue long-running ops via PGMQ/RabbitMQ (`202 Accepted` with `task_id`)
- **Platform MCP & Built-in AI Autonomous Ops Agent** (`ai.use` / `ai.config.write`, see [http/ai.http](./http/ai.http))
  - `POST /api/v1/mcp`: Streamable HTTP MCP server exposing **78** RBAC-scoped tools (diagnostics, cluster/node events, drain preflight, workloads/rollbacks/jobs, storage/snapshots/HPA/PDB/Network/Gateway API/K8s RBAC/Governance, CRDs, Helm Releases, dry-run & multi-doc YAML apply, SSH/Pod file & command helpers) with MCP `ToolAnnotations` risk levels and AI audit tagging (`execution_source=ai` with AI badge in Audit Logs)
  - Integrated in-process AI agent inside `cmd/server` (unified PostgreSQL schema, trimmed Google ADK-Go runtime, OpenAI-compatible LLM adapter, direct in-process MCP execution): provides `/api/v1/ai/runtime`, `/api/v1/ai/sessions`, background async `/runs` & SSE `/events`, inline chat approval cards (`read_only` / `approval` / `full`), and System Settings model/policy management
- **Extended Resource Catalog & Heterogeneous Allocation UI** (`settings.resources.write`, see [http/resource-catalog.http](./http/resource-catalog.http))
  - Persisted PostgreSQL resource catalog (`extended_resource_definitions`) seeded with 48+ built-in definitions covering NVIDIA/AMD/Intel/Ascend/Cambricon/Enflame/Iluvatar/Moore Threads/Hygon/MetaX/HAMi vGPU/ACK/TKE/TPU/Neuron/Gaudi/FPGA accelerators, RDMA/Mellanox/RoCE/SR-IOV/ENI/EFA/Multus networking, Hugepages, and Ephemeral/Local Storage, manageable under System Settings (`/api/v1/resource-catalog`)
  - End-to-end visualization & quota support across Cluster Diagnostics, Node List (adaptive summary strip + node filtering), Node Detail (grouped slot blocks / progress bars + hardware model detection from node labels + per-Pod extended badges), Pod/Workload Detail (container extended requests/limits + ingress/egress bandwidth & Multus interfaces), and Namespace ResourceQuota (`extended_hard` / `extended_quotas`)
