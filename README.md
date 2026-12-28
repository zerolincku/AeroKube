<div align="center">

<img src="./web/public/icon.svg" width="64" height="64" alt="AeroKube Logo" />

# AeroKube

**Lightweight, Enterprise-Ready Multi-Cluster Kubernetes & Heterogeneous GPU Management Platform**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19.3-61DAFB?logo=react&logoColor=black)](https://react.dev/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-Multi--Cluster-326CE5?logo=kubernetes&logoColor=white)](https://kubernetes.io/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![MCP](https://img.shields.io/badge/MCP-78%20Tools-7C3AED)](./docs/ai-agent架构与接口设计.md)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](./LICENSE)

English | [简体中文](./README-zh.md)

[Features](#features) · [Screenshots](#screenshots) · [Architecture](#architecture) · [Quick Start](#quick-start) · [Tech Stack](#tech-stack) · [Documentation](#documentation) · [License](#license)

</div>

---

`AeroKube` is a modern Kubernetes control plane built for private, hybrid, and AI-infrastructure clouds. It combines multi-cluster lifecycle management, heterogeneous GPU & accelerator observability, fine-grained cluster/namespace RBAC, and an in-process AI Ops assistant into a single lightweight platform that ships either as Docker containers or a single Go binary with an embedded web console.

![AeroKube Platform Overview](./docs/screenshots/overview.png)

## Features

### Multi-Cluster Kubernetes Operations
- **Cluster Lifecycle & Diagnostics**: Direct KubeConfig onboarding with AES-256-GCM credential encryption, connectivity prechecks, APIServer health & TLS certificate expiry alerts, CoreDNS/MetricsServer/Gateway API/StorageClass checks, and a cross-namespace Events Center.
- **Node Operations & Host Access**: Switch between high-density Table and Node Blade views; manage labels, annotations, and taints; run PDB-aware drain preflights; connect via Node WebSSH (with HostKey TOFU verification) and browse/transfer host files directly in the console.
- **Workloads, Pods & Visual Creation**: Full CRUD, scaling, rolling restart, revision rollback, topology graph, visual creation wizard, and multi-document YAML apply with dry-run across Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, ReplicaSets, HPAs, and PDBs. Live Pod logs, Web Terminal, ephemeral debug containers, port-forwarding, and container file operations built in.
- **Full Resource Ecosystem**: Native support for Namespaces (ResourceQuotas, LimitRanges, PSA), Services, Ingresses, NetworkPolicies, **Gateway API** (`v1`/`v1beta1`, with traffic topology & grouped HTTPRoute rules), ConfigMaps, masked & audited Secrets, Storage & VolumeSnapshots, K8s RBAC, Admission Webhooks, **Helm Releases**, and **CRDs**.

### Heterogeneous GPU & Accelerator Observability
- **48+ Built-in Resource Catalog**: Persisted extended resource catalog covering NVIDIA, AMD, Intel, Huawei Ascend, Cambricon, Enflame, Iluvatar, Moore Threads, Hygon, MetaX, HAMi vGPU, ACK/TKE shared GPU, TPU, Neuron, Gaudi, FPGA, RDMA/RoCE, SR-IOV, Multus, and Hugepages—fully customizable in System Settings.
- **End-to-End Allocation Visibility**: Accelerator slot matrices on Node Blades, GPU Pool telemetry strips on Workload views, per-Pod accelerator badges, and extended ResourceQuota configuration at the Namespace level.

### Built-in AI Autonomous Ops & MCP Server
- **RBAC-Scoped MCP Server**: Exposes 78 Kubernetes operational tools over Streamable HTTP with risk-level annotations, dynamically filtered by the caller's real platform permissions.
- **In-Process AI Ops Assistant**: One-click read-only diagnosis from Overview, Workloads, Pods, or Events; background async execution with SSE streaming; configurable `read_only`, `approval`, and `full` execution policies with inline write-approval cards and AI-tagged audit trails.

### Enterprise Security & Precision Console
- **Server-Verified RBAC & Data Scopes**: Opaque Bearer sessions, per-cluster and per-namespace read/write whitelists, isolated `nodes.ssh` / `pods.exec` guards, login lockout protection, and immutable audit logs.
- **Precision Dual-Theme UI**: Pearl (Light) & Obsidian (Dark) themes, top-nav global cluster/namespace scope bar, `en` / `zh-CN` bilingual support, `Cmd/Ctrl + K` command palette, and global server-side sorting.

## Screenshots

| Workloads & GPU Pool Telemetry | Nodes Blade View & Accelerator Slot Matrix |
| :---: | :---: |
| ![Deployments](./docs/screenshots/deployments.png) | ![Nodes Blade View](./docs/screenshots/nodes.png) |

| Resource Topology Graph | Interactive Pod Web Terminal |
| :---: | :---: |
| ![Resource Topology Graph](./docs/screenshots/topology.png) | ![Pod Web Terminal](./docs/screenshots/terminal.png) |

| Pods & Diagnostics | Built-in AI Ops Assistant |
| :---: | :---: |
| ![Pods & Diagnostics](./docs/screenshots/pods.png) | ![AI Ops Assistant](./docs/screenshots/ai-ops.png) |

| Obsidian Dark Mode | Minimalist Console Sign-in |
| :---: | :---: |
| ![Obsidian Dark Mode](./docs/screenshots/deployments-dark.png) | ![Console Sign-in](./docs/screenshots/login.png) |

## Architecture

```mermaid
flowchart LR
    UI["Web Console\nReact 19 · Tailwind 4"] --> API["AeroKube Control Plane\nGo 1.27 · Gin · RBAC"]
    API --> AI["In-Process AI Ops Agent\nGoogle ADK-Go · 78 MCP Tools"]
    API --> DB["SQLite (default, zero deps)\nor PostgreSQL 18"]
    API --> OPT["Optional Cache\nMemory (default) / PG / Redis"]
    API --> K8S["Multi-Cluster Kubernetes\nClient-Go · WebSSH · Pod Exec"]
    AI --> API
```

## Quick Start

### Option 1: Zero-Dependency Single Binary (SQLite + Memory Cache)

```bash
# Build single binary with embedded UI & database migrations (pure Go, CGO_ENABLED=0)
CGO_ENABLED=0 make build-embed-ui

# Bootstrap administrator (auto-creates ./data/aero-kube.db without a config file)
APP_BOOTSTRAP_PASSWORD='your-strong-password' ./bin/server bootstrap-admin -username admin

# Start server (:8080 by default, or pass -c config.yaml)
./bin/server start
```

### Option 2: Single-Container Docker (SQLite + Embedded UI)

```bash
# Build ARM64 single-container image (use linux/amd64 for x86_64)
docker buildx build --platform linux/arm64 -f Dockerfile.sqlite -t aero-kube:sqlite-arm64 --load .

# First run initializes SQLite DB, encryption key (.encryption_key), and admin account:
# - If APP_BOOTSTRAP_PASSWORD is unset, a random password is generated and logged once
# - Or pass -e APP_BOOTSTRAP_PASSWORD='<12-72 byte strong password>'
docker run -d --name aero-kube \
  -p 127.0.0.1:8088:8080 \
  -v aero-kube-data:/app/data \
  aero-kube:sqlite-arm64
```

### Option 3: Docker Compose (PostgreSQL + Control Plane + Web Console)

```bash
# Build and start PostgreSQL + Control Plane + Web Console
make web-up
```

Once healthy, bootstrap an administrator account and open **http://127.0.0.1:8088**.

### Option 4: Local Development

**Prerequisites**: Go `1.27+`, Node.js `>= 20.19.0`, `pnpm 10.18+` (Docker optional, only needed for PostgreSQL 18 / Redis mode).

```bash
# 1. Optional: copy config (defaults to SQLite ./data/aero-kube.db + memory cache)
cp configs/config.yaml.example config.yaml
# To use PostgreSQL 18 instead, run `make dev-db` and set database.driver=postgres / dsn

# 2. Bootstrap the initial administrator (password: 12-72 bytes)
read -r -s APP_BOOTSTRAP_PASSWORD
export APP_BOOTSTRAP_PASSWORD
go run ./cmd/server bootstrap-admin -c config.yaml -username admin
unset APP_BOOTSTRAP_PASSWORD

# 3. Start the Go control plane (:8090)
make run

# 4. In a second terminal, start the React web console
make web-install
make web-dev
```

## Tech Stack

| Layer | Technologies |
| :--- | :--- |
| **Control Plane** | Go 1.27, Gin, `k8s.io/client-go`, `database/sql` + thin `Dialect`, `golang-migrate` (`go:embed`), `go-arch-lint` |
| **Storage & Cache** | Default SQLite (`modernc.org/sqlite`, WAL read/write split, `memory` cache, in-process lease lock); optional PostgreSQL 18 (`pgx/v5/stdlib`) & Redis |
| **Web Console** | React 19.3, TypeScript 6, Vite 8 (React Compiler), Tailwind CSS 4, Radix UI, Zustand, xterm.js, i18next |
| **AI & Integration** | Google ADK-Go, OpenAI-compatible LLM providers, Streamable HTTP MCP Server |

## Development Commands

```bash
make build            # Build control-plane binary (bin/server; supports CGO_ENABLED=0)
make build-embed-ui   # Build frontend and embed into bin/server
make test             # Run go-arch-lint + Go tests (incl. real SQLite repo & E2E tests)
make verify           # Full backend gate (arch-lint, race, vet, golangci-lint, govulncheck)
make web-verify       # Full frontend gate (ESLint + Vitest + TypeScript & Vite build)
make new-migration name=xxx DRIVER=sqlite   # Create migration pair (keep sqlite/ & postgres/ in sync)
```

## Documentation

- [AI Collaboration Entry (`AGENTS.md`)](./AGENTS.md)
- [Backend Developer Manual (ZH)](./docs/ai/后端开发规范与手册.md)
- [Frontend Developer Manual (ZH)](./docs/ai/前端开发规范与手册.md)
- [AI Agent Architecture & Design (ZH)](./docs/ai-agent架构与接口设计.md)
- [RBAC Operations Guide (ZH)](./docs/RBAC接口与运维.md)
- [HTTP Request Examples (`http/`)](./http/) — ready-to-run `.http` collections for REST Client / JetBrains HTTP Client

## License

Copyright (c) 2026 zerolinck (`zerolinck@foxmail.com`).

This project is licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)** — see the [LICENSE](./LICENSE) file for details.
