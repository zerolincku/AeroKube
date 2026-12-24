<div align="center">

<img src="./web/public/icon.svg" width="64" height="64" alt="AeroKube Logo" />

# AeroKube

**轻量、企业级云原生多集群 Kubernetes 与异构算力管理平台**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19.3-61DAFB?logo=react&logoColor=black)](https://react.dev/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-Multi--Cluster-326CE5?logo=kubernetes&logoColor=white)](https://kubernetes.io/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18%20%2B%20PGMQ-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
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
- **完整生态资源家族**：原生支持命名空间（配额、LimitRange、PSA 安全准入）、Service、Ingress、NetworkPolicy、**Gateway API**（`v1`/`v1beta1`）、ConfigMap、脱敏与审计解密 Secret、存储卷与快照（VolumeSnapshot）、K8s RBAC、准入 Webhook、**Helm Releases** 与 **CRD** 管理。

### 异构 GPU 与加速卡算力可视化
- **48+ 内置扩展资源目录**：基于 PostgreSQL 持久化维护，开箱覆盖 NVIDIA、AMD、Intel、华为昇腾、寒武纪、燧原、天数、摩尔线程、海光、沐曦、HAMi vGPU、ACK/TKE 共享 GPU、TPU、Neuron、Gaudi、FPGA、RDMA/RoCE、SR-IOV、Multus 与大页内存，支持在系统设置页灵活自定义。
- **全链路算力透出**：贯通节点刀片加速卡槽位矩阵、工作负载 GPU 算力池条、Pod 异构占用徽章以及命名空间级扩展资源配额配置。

### 内置 MCP Server 与一体化 AI 自主运维助手
- **RBAC 权限裁剪的 MCP Server**：内置 Streamable HTTP MCP Server，按当前用户真实权限动态暴露 78 个 Kubernetes 运维工具，并附带操作风险分级注解。
- **进程内 AI 运维助手**：支持在概览、工作负载、Pod、事件页一键发起只读故障诊断，后台异步运行并 SSE 流式推送进度；提供 `read_only` / `approval` / `full` 三级执行策略、对话内联审批卡片与全链路 AI 审计标记。

### 企业级安全治理与 Precision 控制台
- **服务端实时鉴权与数据域隔离**：不透明会话令牌、集群/命名空间级读写白名单、`nodes.ssh` / `pods.exec` 高危权限独立守卫、连续登录失败锁定保护与完整操作审计日志。
- **现代双主题控制台**：Pearl 浅色与 Obsidian 暗色双主题、顶部全局集群/命名空间作用域栏、中英双语切换、`Cmd/Ctrl + K` 全局搜索、全量服务端跨页排序与异步任务中心。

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
    API --> PG["PostgreSQL 18 + PGMQ\n元数据 · 会话 · 审计 · 异步任务"]
    API --> OPT["可选缓存与消息队列\nPG 内置 或 Redis / RabbitMQ"]
    API --> K8S["多集群 Kubernetes\nClient-Go · WebSSH · Pod Exec"]
    AI --> API
```

## 快速开始

### 方式一：Docker Compose 一键体验

```bash
# 启动 PostgreSQL + 控制面服务 + Web 控制台
make web-up
```

服务就绪后初始化管理员账号，访问 **http://127.0.0.1:8088**。

### 方式二：本地源码开发

**环境要求**：Go `1.27+`、Node.js `>= 20.19.0`、`pnpm 10.18+`、Docker 与 Docker Compose。

```bash
# 1. 初始化配置并启动 PostgreSQL 18（含 PGMQ）
cp configs/config.yaml.example config.yaml
make dev-db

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

### 方式三：单二进制内嵌发布

将前端静态资源直接内嵌至 Go 控制面二进制，实现零前端容器依赖的单文件部署：

```bash
make build-embed-ui
./bin/server start -c config.yaml
```

## 技术栈

| 分层 | 核心技术 |
| :--- | :--- |
| **后端控制面** | Go 1.27、Gin、`k8s.io/client-go`、`pgx/v5`、`sqlc`、`golang-migrate`、`go-arch-lint` |
| **存储与异步编排** | PostgreSQL 18 + PGMQ（内置缓存、任务队列、Outbox 与分布式锁），可选无缝切换 Redis / RabbitMQ |
| **前端控制台** | React 19.3、TypeScript 6、Vite 8（React Compiler）、Tailwind CSS 4、Radix UI、Zustand、xterm.js、i18next |
| **AI 与协议扩展** | Google ADK-Go、OpenAI 兼容协议模型适配、Streamable HTTP MCP Server |

## 常用开发与验证命令

```bash
make build            # 编译控制面二进制 bin/server
make build-embed-ui   # 编译前端并内嵌为单二进制 bin/server
make test             # 运行架构分层检查 (go-arch-lint) + Go 单元测试
make verify           # 严格后端门禁（arch-lint、race、vet、golangci-lint、govulncheck）
make web-verify       # 完整前端质量门禁（ESLint + Vitest + TypeScript & Vite 构建）
make sqlc             # 根据 db/queries/*.sql 重新生成类型安全代码
```

## 目录结构

```text
cmd/server/     控制面入口（start / bootstrap-admin / reset-password / version）
configs/        配置模板（config.yaml.example）
db/             PostgreSQL 迁移文件（migrations）与 sqlc 查询定义（queries）
internal/       控制面核心代码（app / config / database / handler / middleware / model / repository / service / webui / worker）
pkg/            可复用基础设施包（cache / lock / outbox / queue / crypto / kubeclient / llm / sshclient）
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
