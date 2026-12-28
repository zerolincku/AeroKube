<div align="center">

<img src="./web/public/icon.svg" width="64" height="64" alt="AeroKube Logo" />

# AeroKube

**轻量、企业级云原生多集群 Kubernetes 与异构算力管理平台**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19.3-61DAFB?logo=react&logoColor=black)](https://react.dev/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-Multi--Cluster-326CE5?logo=kubernetes&logoColor=white)](https://kubernetes.io/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![MCP](https://img.shields.io/badge/MCP-78%20Tools-7C3AED)](./docs/ai-agent架构与接口设计.md)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](./LICENSE)

[English](./README.md) | 简体中文

[核心特性](#核心特性) · [界面预览](#界面预览) · [系统架构](#系统架构) · [快速开始](#快速开始) · [技术栈](#技术栈) · [文档与参考](#文档与参考) · [开源协议](#开源协议)

</div>

---

`AeroKube` 面向私有化部署、混合云与 AI 智算集群场景，集多集群 Kubernetes 全生命周期运维、异构 GPU / 加速卡算力可视化、集群与命名空间级细粒度 RBAC 数据权限、以及进程内一体化 AI 自主运维助手于一身。支持 Docker Compose 容器化部署，也支持通过 `make build-embed-ui` 将前后端打包为单个 Go 二进制交付。

![AeroKube Platform Overview](./docs/screenshots/overview.png)

## 核心特性

### 多集群全栈 Kubernetes 运维
- **集群纳管与健康诊断**：KubeConfig 直连导入（AES-256-GCM 凭证加密）与连通性预检，内置 APIServer 就绪检查、客户端证书到期预警、CoreDNS / MetricsServer / Gateway API / 默认存储类巡检，以及跨命名空间事件中心。
- **节点运维与宿主机交互**：支持高信息密度表格与节点刀片卡片双视图，覆盖标签/注解/污点维护、PDB 感知排空预检、节点 WebSSH（HostKey TOFU 指纹校验）与宿主机文件在线浏览/传输。
- **工作负载、Pod 诊断与可视化创建**：覆盖 Deployment、StatefulSet、DaemonSet、Job、CronJob、ReplicaSet、HPA 与 PDB 的扩缩容、滚动重启、历史回滚、资源拓扑图、表单创建向导与多文档 YAML Dry-Run/Apply；内置 Pod 实时日志流、Web 终端、临时调试容器、端口转发与容器文件操作。
- **完整生态资源家族**：原生支持命名空间（配额、LimitRange、PSA 安全准入）、Service、Ingress、NetworkPolicy、**Gateway API**（`v1`/`v1beta1`，支持流量拓扑与 HTTPRoute 规则分组展示）、ConfigMap、脱敏与审计解密 Secret、存储卷与快照（VolumeSnapshot）、K8s RBAC、准入 Webhook、**Helm Releases** 与 **CRD** 管理。

### 异构 GPU 与加速卡算力可视化
- **48+ 内置扩展资源目录**：基于 PostgreSQL 持久化维护，开箱覆盖 NVIDIA、AMD、Intel、华为昇腾、寒武纪、燧原、天数、摩尔线程、海光、沐曦、HAMi vGPU、ACK/TKE 共享 GPU、TPU、Neuron、Gaudi、FPGA、RDMA/RoCE、SR-IOV、Multus 与大页内存，支持在系统设置页灵活自定义。
- **全链路算力透出**：贯通节点刀片加速卡槽位矩阵、工作负载 GPU 算力池条、Pod 异构占用徽章以及命名空间级扩展资源配额配置。

### 内置 MCP Server 与一体化 AI 自主运维助手
- **RBAC 权限裁剪的 MCP Server**：内置 Streamable HTTP MCP Server，按当前用户真实权限动态暴露 78 个 Kubernetes 运维工具，并附带操作风险分级注解。
- **进程内 AI 运维助手**：支持在概览、工作负载、Pod、事件页一键发起只读故障诊断，后台异步运行并 SSE 流式推送进度；提供 `read_only` / `approval` / `full` 三级执行策略、对话内联审批卡片与全链路 AI 审计标记。

### 企业级安全治理与 Precision 控制台
- **服务端实时鉴权与数据域隔离**：不透明会话令牌、集群/命名空间级读写白名单、`nodes.ssh` / `pods.exec` 高危权限独立守卫、连续登录失败锁定保护与完整操作审计日志。
- **现代双主题控制台**：Pearl 浅色与 Obsidian 暗色双主题、顶部全局集群/命名空间作用域栏、中英双语切换、`Cmd/Ctrl + K` 全局搜索与全量服务端跨页排序。

## 界面预览

| 工作负载与 GPU 算力池（Workloads） | 节点刀片视图与异构加速卡槽位矩阵（Nodes） |
| :---: | :---: |
| ![Deployments](./docs/screenshots/deployments.png) | ![Nodes Blade View](./docs/screenshots/nodes.png) |

| 资源拓扑图（Resource Topology） | 容器 Web 终端（Web Terminal） |
| :---: | :---: |
| ![Resource Topology Graph](./docs/screenshots/topology.png) | ![Pod Web Terminal](./docs/screenshots/terminal.png) |

| 容器组与实时诊断（Pods） | 内置 AI 自主运维助手（AI Ops） |
| :---: | :---: |
| ![Pods & Diagnostics](./docs/screenshots/pods.png) | ![AI Ops Assistant](./docs/screenshots/ai-ops.png) |

| Obsidian 暗色主题（Dark Mode） | 极简控制台登录页（Sign-in） |
| :---: | :---: |
| ![Obsidian Dark Mode](./docs/screenshots/deployments-dark.png) | ![Console Sign-in](./docs/screenshots/login.png) |

## 系统架构

```mermaid
flowchart LR
    UI["Web 控制台\nReact 19 · Tailwind 4"] --> API["AeroKube 控制面\nGo 1.27 · Gin · RBAC"]
    API --> AI["进程内 AI 运维助手\nGoogle ADK-Go · 78 MCP Tools"]
    API --> DB["SQLite（默认，零依赖）\n或 PostgreSQL 18"]
    API --> OPT["可选缓存\nMemory（默认）/ PG / Redis"]
    API --> K8S["多集群 Kubernetes\nClient-Go · WebSSH · Pod Exec"]
    AI --> API
```

## 快速开始

### 方式一：单二进制零依赖启动（SQLite + 内存缓存）

```bash
# 构建内嵌前端与数据库迁移的单二进制（纯 Go，CGO_ENABLED=0）
CGO_ENABLED=0 make build-embed-ui

# 无需配置文件直接初始化管理员（自动创建 ./data/aero-kube.db）
APP_BOOTSTRAP_PASSWORD='your-strong-password' ./bin/server bootstrap-admin -username admin

# 启动控制面（默认监听 :8080，也可通过 -c config.yaml 指定配置）
./bin/server start
```

### 方式二：单容器 Docker（SQLite + 内嵌前端）

```bash
# 构建 ARM64 单容器镜像（amd64 将 --platform 改为 linux/amd64）
docker buildx build --platform linux/arm64 -f Dockerfile.sqlite -t aero-kube:sqlite-arm64 --load .

# 首次启动自动初始化 SQLite 库、加密密钥（.encryption_key）与管理员账号：
# - 未传 APP_BOOTSTRAP_PASSWORD 时随机生成并在首次日志中打印一次
# - 也可通过 -e APP_BOOTSTRAP_PASSWORD='<12~72字节强密码>' 自定义
docker run -d --name aero-kube \
  -p 127.0.0.1:8088:8080 \
  -v aero-kube-data:/app/data \
  aero-kube:sqlite-arm64
```

### 方式三：Docker Compose 一键体验（PostgreSQL）

```bash
# 启动 PostgreSQL + 控制面服务 + Web 控制台
make web-up
```

服务就绪后初始化管理员账号，访问 **http://127.0.0.1:8088**。

### 方式四：本地源码开发

**环境要求**：Go `1.27+`、Node.js `>= 20.19.0`、`pnpm 10.18+`（Docker 可选，仅切换 PostgreSQL 18 / Redis 模式时需要）。

```bash
# 1. （可选）初始化配置，默认使用 SQLite ./data/aero-kube.db 与 memory 缓存
cp configs/config.yaml.example config.yaml
# 如需切换 PostgreSQL 18，先执行 make dev-db 并配置 database.driver=postgres / dsn

# 2. 初始化首个平台管理员（密码长度 12-72 字节）
read -r -s APP_BOOTSTRAP_PASSWORD
export APP_BOOTSTRAP_PASSWORD
go run ./cmd/server bootstrap-admin -c config.yaml -username admin
unset APP_BOOTSTRAP_PASSWORD

# 3. 启动 Go 控制面服务（默认监听 :8090）
make run

# 4. 在另一终端启动 React 前端控制台
make web-install
make web-dev
```

## 技术栈

| 分层 | 核心技术 |
| :--- | :--- |
| **后端控制面** | Go 1.27、Gin、`k8s.io/client-go`、`database/sql` + 薄方言（`Dialect`）、`golang-migrate`（`go:embed`）、`go-arch-lint` |
| **存储与缓存** | 默认 SQLite（`modernc.org/sqlite`，WAL 读写分池 + `memory` 缓存与进程内租约锁）；可选切换 PostgreSQL 18（`pgx/v5/stdlib`）与 Redis |
| **前端控制台** | React 19.3、TypeScript 6、Vite 8（React Compiler）、Tailwind CSS 4、Radix UI、Zustand、xterm.js、i18next |
| **AI 与协议扩展** | Google ADK-Go、OpenAI 兼容协议模型适配、Streamable HTTP MCP Server |

## 常用开发与验证命令

```bash
make build            # 编译控制面二进制 bin/server（支持 CGO_ENABLED=0）
make build-embed-ui   # 编译前端并内嵌为单二进制 bin/server
make test             # 运行架构分层检查 (go-arch-lint) + Go 测试（含真实 SQLite 仓储与 E2E）
make verify           # 严格后端门禁（arch-lint、race、vet、golangci-lint、govulncheck）
make web-verify       # 完整前端质量门禁（ESLint + Vitest + TypeScript & Vite 构建）
make new-migration name=xxx DRIVER=sqlite   # 新增迁移文件（双驱动需同步维护 sqlite/ 与 postgres/）
```

## 目录结构

```text
cmd/server/     控制面入口（start / bootstrap-admin / version）
configs/        配置模板（config.yaml.example）
db/migrations/  内嵌数据库迁移脚本（sqlite/ 与 postgres/，通过 embed.go 内嵌）
internal/       控制面核心代码（app / config / database / handler / middleware / model / repository / service / webui）
pkg/            可复用基础设施包（cache / lock / crypto / kubeclient / llm / sshclient）
web/            AeroKube React 控制台前端工程
docs/           架构设计、运维规范手册与界面截图
http/           可直接执行的 HTTP 联调请求集合
```

## 文档与参考

- [AI 协作总入口（`AGENTS.md`）](./AGENTS.md)
- [后端开发规范与手册](./docs/ai/后端开发规范与手册.md)
- [前端开发规范与手册](./docs/ai/前端开发规范与手册.md)
- [AI Agent 架构与接口设计](./docs/ai-agent架构与接口设计.md)
- [RBAC 接口与运维说明](./docs/RBAC接口与运维.md)
- [HTTP 联调示例集合（`http/`）](./http/)（支持 VS Code REST Client / JetBrains HTTP Client）

## 开源协议

Copyright (c) 2026 zerolinck (`zerolinck@foxmail.com`).

本项目基于 **GNU Affero General Public License v3.0 (AGPL-3.0)** 协议开源，完整条款请参见 [LICENSE](./LICENSE)。
