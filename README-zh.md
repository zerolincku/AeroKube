# AeroKube

[English](./README.md) | 简体中文

> 云原生多集群容器管理平台 —— 与 `aero-cloud` 私有云一脉相承的企业级容器底座。

`AeroKube` 定位为面向企业私有化与混合云场景的轻量、高可靠云原生容器平台（对标 KubeSphere / DaoCloud DCE）。项目沿用 `aero-cloud` 的工程规范与双模式交付架构，并基于最新的 `go-template` 与 `react-template` 构建控制面底座，开箱自带完整的服务端 RBAC 用户/角色/权限/会话管理、操作审计、PostgreSQL + PGMQ 异步消息队列、分布式锁与现代化云管控制台。

## 核心架构与特性

```mermaid
flowchart LR
    UI["AeroKube Web 控制台"] --> API["AeroKube Server (Gin)"]
    API --> PG["PostgreSQL 18 + PGMQ"]
    API --> CACHE["PG TTL Cache / Redis"]
    API --> QUEUE["TaskQueue / Outbox"]
    QUEUE --> K8S["多集群 Kubernetes / KubeAgent"]
```

- **高可靠 Go 控制面**：基于 `Go 1.27`、`Gin`、`pgx/v5`、`sqlc`、`golang-migrate` 构建，通过 `.go-arch-lint.yml` 强制保障清晰的架构分层。
- **开箱即用的企业级鉴权与审计**：内置真实服务端会话（Bearer Opaque Token）、细粒度 RBAC 角色权限控制、乐观锁并发保护、账号锁定保护与完整操作审计日志；预留集群侧 Agent `Token` 独立纳管通道。
- **原生异步编排能力**：默认内置基于 PostgreSQL 的 TTL 缓存、事务级/租约级分布式锁（`pkg/lock`）、`PGMQ` 消息队列（`pkg/queue`）与事务性 Outbox 发布器（`pkg/outbox`），亦可按配置无缝切换至 Redis / RabbitMQ。
- **双模式现代化控制台（`web/`）**：基于 `React 19.3`、`TypeScript 6`、`Vite 8`、`Tailwind CSS 4` 与 `Radix UI` 打造，支持中英双语切换、暗色模式、`Cmd/Ctrl + K` 全局快捷指令面板；支持 **Caddy 独立容器部署** 与 **Go 单二进制内嵌发布（`make build-embed-ui`）**。

## 环境要求

- Go `1.27.0+`
- Node.js `>= 20.19.0` 与 `pnpm 10.18.1`
- Docker 与 Docker Compose（用于 PostgreSQL 18 + PGMQ 本地开发与集成测试）

## 快速开始

### 1. 启动数据库并初始化配置

```bash
cp configs/config.yaml.example config.yaml
make dev-db
```

### 2. 初始化首个平台管理员并启动后端

```bash
# 安全输入初始管理员密码（至少 12 字符，不超过 72 字节）
read -r -s APP_BOOTSTRAP_PASSWORD
export APP_BOOTSTRAP_PASSWORD
go run ./cmd/server bootstrap-admin -c config.yaml -username admin
unset APP_BOOTSTRAP_PASSWORD

# 启动控制面服务（默认本地配置监听 :8090）
make run
```

健康与就绪检查：

```bash
curl -fsSL http://127.0.0.1:8090/healthz
curl -fsSL http://127.0.0.1:8090/readyz
```

### 3. 启动前端控制台

```bash
make web-install
make web-dev
```

默认开发服务器会将 `/api` 代理至 `http://127.0.0.1:8090`（可通过 `BACKEND_URL=http://127.0.0.1:18080 make web-dev` 覆盖）。

## 常用构建与验证命令

```bash
# 后端构建与测试
make build                 # 编译控制面二进制 bin/server
make build-embed-ui        # 编译前端并内嵌为单二进制 bin/server
make test                  # 运行架构分层检查 (go-arch-lint) + Go 单元测试
make verify                # 严格后端门禁（格式、架构、竞态测试、golangci-lint、govulncheck）
make new-migration name=xx # 创建成对的数据库迁移文件 (db/migrations)
make sqlc                  # 根据 db/queries/*.sql 重新生成类型安全代码

# 前端构建与测试
make web-lint              # 前端 ESLint 检查
make web-test              # 前端 Vitest 单元测试
make web-build             # 前端生产构建
make web-verify            # 完整前端质量门禁 (lint + test + build)

# 容器化一键预览
make web-up                # Docker Compose 启动 PostgreSQL + Server + Web (http://127.0.0.1:8088)
```

## 目录结构

```text
cmd/server              控制面服务入口（start / bootstrap-admin / reset-password / version）
configs/                配置模板（config.yaml.example）
db/migrations/          PostgreSQL 数据库迁移文件（up/down 成对）
db/queries/             sqlc SQL 查询定义
internal/app/           应用依赖装配、路由注册与生命周期管理
internal/config/        Viper 配置加载与校验（APP_ 环境变量前缀）
internal/database/      pgxpool 连接池、自动迁移与 Transactor 事务封装
internal/handler/       HTTP Handler 层
internal/middleware/    RequestID、Auth、RBAC、RateLimit、Recovery、Logger 中间件
internal/model/         DTO、分页模型、鉴权上下文与事件结构
internal/repository/    sqlc 数据访问仓储层
internal/response/      统一 HTTP 响应与错误码映射
internal/service/       核心业务逻辑与事务边界
internal/sqlcgen/       sqlc 生成代码
internal/webui/         可选单二进制内嵌 Web UI 路由托管（-tags embed_ui）
pkg/cache/              PostgreSQL / Redis 统一缓存抽象
pkg/lock/               PostgreSQL 事务锁与租约分布式锁
pkg/outbox/             事务性 Outbox 消息发布器
pkg/queue/              PGMQ / RabbitMQ 消息队列与 Topic 广播抽象
web/                    AeroKube React 云管前端控制台
docs/ai/                前后端 AI 协作与工程开发规范手册
http/                   HTTP 接口联调示例（rbac.http / clusters.http / workloads.http / resources.http / health.http）
```

## 开发规范文档

- [AI 协作总入口](./AGENTS.md)
- [后端开发规范与手册](./docs/ai/后端开发规范与手册.md)
- [前端开发规范与手册](./docs/ai/前端开发规范与手册.md)
- [RBAC 接口与运维说明](./docs/RBAC接口与运维.md)

## 核心 API 索引

完整请求示例见 [http/rbac.http](./http/rbac.http)、[http/clusters.http](./http/clusters.http)、[http/workloads.http](./http/workloads.http) 与 [http/resources.http](./http/resources.http)：

- **角色集群与命名空间数据权限**（`rbac.roles.read` / `rbac.roles.write`）
  - `GET / PUT /api/v1/rbac/roles/:roleId/cluster-scopes`：配置角色可读写/只读的集群与 Namespace 白名单（空规则默认不限范围，`superadmin` 始终不受限）
- **集群纳管、节点运维与实时指标**（`clusters.read` / `clusters.write`）
  - `POST /api/v1/clusters/test-connection`：KubeConfig 安全校验与连通性预检
  - `GET /api/v1/clusters` · `POST /api/v1/clusters`：集群分页查询、全局容量统计与直连导入（AES-256-GCM 凭证加密）
  - `GET /api/v1/clusters/:clusterId` · `PATCH /api/v1/clusters/:clusterId` · `DELETE /api/v1/clusters/:clusterId`：集群详情、更新与软删除
  - `PUT /api/v1/clusters/:clusterId/credential` · `POST /api/v1/clusters/:clusterId/sync`：凭证轮换与手动同步
  - `GET /api/v1/clusters/:clusterId/nodes` · `GET /api/v1/clusters/:clusterId/nodes/:nodeName` · `GET /api/v1/clusters/:clusterId/metrics/nodes`：节点列表、节点详情/YAML 与 Metrics Server 实时水位
  - `PUT /api/v1/clusters/:clusterId/nodes/:nodeName/cordon` · `POST .../drain` · `PATCH .../metadata`：节点封锁/恢复、驱逐与标签/污点管理
  - `GET / DELETE /api/v1/clusters/:clusterId/nodes/:nodeName/ssh/profile` · `WS GET .../ssh` · `GET .../ssh/files` · `POST .../ssh/files/upload` · `GET .../ssh/files/download`：节点 SSH 配置管理、WebSSH 终端与宿主机文件浏览/上传/下载
  - `POST /api/v1/auth/ws-ticket`：签发一次性 WebSocket 鉴权票据（用于节点 WebSSH、Pod Exec、Pod 实时日志流）
- **集群原生 Namespace 与配额管理**（`namespaces.read` / `namespaces.write`）
  - `GET / POST /api/v1/clusters/:clusterId/namespaces`：查询原生命名空间与配额使用率、创建命名空间
  - `GET / PATCH / DELETE /api/v1/clusters/:clusterId/namespaces/:name`：命名空间详情/YAML、别名/Labels 维护与安全删除
  - `PUT /api/v1/clusters/:clusterId/namespaces/:name/quota`：维护受管 ResourceQuota 与 LimitRange
- **工作负载、Pod 诊断与 Apply YAML**（`workloads.read` / `workloads.write`）
  - `POST /api/v1/clusters/:clusterId/apply-yaml`：多文档 YAML 预检（`dry_run`）与集群级应用（同时支撑可视化表单创建向导）
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/workloads/:kind` · `GET / GET .../topology / PUT .../yaml / DELETE .../:resourceName`：Deployment / StatefulSet / DaemonSet / Job / CronJob 查询、资源关系拓扑图、编辑与删除
  - `PUT .../scale` · `POST .../restart` · `POST .../trigger` · `PUT .../suspend` · `GET .../revisions` · `POST .../rollback`：扩缩容、滚动重启、CronJob 触发、暂停恢复与 Deployment 版本回滚
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/pods` · `GET / GET .../topology / DELETE .../:podName` · `GET .../metrics/pods`：Pod 列表、详情、资源关系拓扑图、删除与实时指标
  - `GET .../:podName/logs` · `WS GET .../:podName/logs/stream` · `WS GET .../:podName/exec` · `GET .../:podName/files` · `POST .../files/upload` · `GET .../files/download` · `GET .../events`：Pod 日志、实时日志流、Web Terminal、容器文件浏览/上传/下载与事件查询
- **网络、配置、存储与 CRD 扩展**（`resources.read` / `resources.write` / `resources.secrets.read` / `resources.secrets.write`）
  - `services` / `ingresses` / `pvcs` / `storageclasses`：列表、详情、YAML 更新与删除
  - **Gateway API 原生支持**（自动探测 `gateway.networking.k8s.io` `v1` / `v1beta1`，适配 Envoy Gateway 等实现）：`GET .../gateway-api/status`、`gatewayclasses`、`gateways`、`httproutes` 列表、详情、YAML 更新与删除
  - `configmaps` / `secrets`：列表、详情、KV 数据更新（`PUT .../data`）、YAML 更新与删除；Secret 支持脱敏查看与显式审计解密（`POST .../reveal`）
  - `GET /api/v1/clusters/:clusterId/crds` · `GET .../:crdName/objects` · `GET / GET .../topology / PUT .../yaml / DELETE .../:objectName`：CRD 与 CustomObject 浏览、资源关系拓扑图及 CRUD
- **高危终端与文件传输细粒度权限**（`nodes.ssh` / `pods.exec`）
  - 节点 WebSSH、SSH 凭证（支持 HostKey TOFU 指纹校验）及宿主机文件传输受 `nodes.ssh` 独立守卫；Pod Web Terminal 与容器文件传输受 `pods.exec` 独立守卫
- **异步任务中心**（`clusters.read` / `clusters.write` / `workloads.write`，详见 [http/tasks.http](./http/tasks.http)）
  - `GET /api/v1/tasks` · `GET /api/v1/tasks/:taskId`：异步任务分页筛选与执行详情查询
  - `POST /api/v1/tasks/node-drain` · `POST /api/v1/tasks/apply-yaml` · `POST /api/v1/tasks/cluster-sync`：基于 PGMQ/RabbitMQ 队列异步提交耗时运维任务（HTTP `202 Accepted`，返回 `task_id`）
- **平台统一 MCP 接口与内置一体化 AI 自主运维助手**（`ai.use` / `ai.config.write`，详见 [docs/ai-agent架构与接口设计.md](./docs/ai-agent架构与接口设计.md) 与 [http/ai.http](./http/ai.http)）
  - `POST /api/v1/mcp`：平台 Streamable HTTP MCP Server，按当前用户 RBAC 权限动态裁剪工具列表并附带 `ToolAnnotations` 风险分级，支持外部 MCP 客户端接入；AI 助手执行的运维操作自动在审计日志中标记 `execution_source=ai`（前端展示 AI 徽章）
  - 一体化内置于 `cmd/server`（共享主库 `aero_kube` + 裁剪版 Google ADK-Go + OpenAI 兼容协议模型适配 + 进程内直调 MCP）：提供 `/api/v1/ai/runtime`、`/api/v1/ai/sessions`、后台异步 `/runs` & SSE `/events`、对话内联审批 `/approvals/:id/decision`、以及系统配置页 `/config/models` 与 `/config/policy`
