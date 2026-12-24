# AeroKube

[English](./README.md) | 简体中文

> 云原生多集群容器与异构算力管理平台 —— 与 `aero-cloud` 私有云一脉相承的企业级容器底座。

`AeroKube` 定位为面向企业私有化与混合云场景的轻量、高可靠云原生容器平台。基于 `Go 1.27`、`Gin`、`pgx/v5`、`sqlc`、`PostgreSQL 18 + PGMQ` 与 `React 19.3 + Vite 8 + Tailwind CSS 4` 构建，提供多集群全生命周期纳管、异构 GPU / 加速卡槽位可视化、集群与命名空间级数据权限 RBAC、内置 78 工具 MCP Server 与一体化 AI 自主运维助手，以及独立容器 / Go 单二进制双模式交付。

![AeroKube Platform Overview](./docs/screenshots/overview.png)

## 界面预览

| 工作负载与 GPU 算力池（Workloads） | 节点刀片视图与异构加速卡槽位矩阵（Nodes） |
| :---: | :---: |
| ![Deployments](./docs/screenshots/deployments.png) | ![Nodes Blade View](./docs/screenshots/nodes.png) |

| 容器组与实时诊断（Pods） | 内置 AI 自主运维助手（AI Ops） |
| :---: | :---: |
| ![Pods & Diagnostics](./docs/screenshots/pods.png) | ![AI Ops Assistant](./docs/screenshots/ai-ops.png) |

| Obsidian 暗色主题（Dark Mode） | 极简控制台登录页（Sign-in） |
| :---: | :---: |
| ![Obsidian Dark Mode](./docs/screenshots/deployments-dark.png) | ![Console Sign-in](./docs/screenshots/login.png) |

## 核心架构与特性

```mermaid
flowchart LR
    UI["AeroKube Web 控制台"] --> API["AeroKube Server (Gin + MCP + AI Agent)"]
    API --> PG["PostgreSQL 18 + PGMQ"]
    API --> CACHE["PG TTL Cache / Redis"]
    API --> QUEUE["TaskQueue / Outbox"]
    API --> K8S["多集群 Kubernetes / WebSSH / Pod Exec"]
```

- **多集群全栈 Kubernetes 运维**：覆盖集群纳管与健康诊断、节点 WebSSH（TOFU 指纹校验）/ 宿主机文件浏览 / 排空预检、命名空间配额与 PSA 准入、全类型工作负载与 Pod 实时日志/终端/临时调试容器/端口转发/拓扑图、表单创建向导与多文档 YAML Apply、网络与 Gateway API、存储与卷快照、K8s RBAC、准入治理、Helm Releases 与 CRD 扩展。
- **异构算力与扩展资源全链路可视化**：内置 48+ 国内外主流异构资源目录（NVIDIA、AMD、华为昇腾、HAMi vGPU、RDMA、SR-IOV、Multus、大页内存等），贯通节点刀片槽位矩阵、工作负载 GPU 池、Pod 占用透出与命名空间配额管理。
- **内置 MCP Server 与一体化 AI 运维助手**：暴露按当前用户 RBAC 动态裁剪的 78 个 MCP 运维工具（`/api/v1/mcp`），进程内集成 AI 自主运维助手，支持一键只读故障诊断、SSE 流式执行、写操作内联审批与全链路 AI 审计标记。
- **高可靠 Go 控制面与原生异步编排**：通过 `.go-arch-lint.yml` 强制保障架构分层；内置服务端不透明会话、集群/命名空间数据域 RBAC、账号锁定保护与完整操作审计，以及基于 PostgreSQL 的 TTL 缓存（`pkg/cache`）、分布式锁（`pkg/lock`）、`PGMQ` 队列（`pkg/queue`）与事务性 Outbox（`pkg/outbox`），支持无缝切换 Redis / RabbitMQ。
- **现代化 Precision 控制台（`web/`）**：采用顶部导航 + 全局集群/命名空间作用域栏设计，提供 Pearl 浅色与 Obsidian 暗色双主题、中英双语切换、`Cmd/Ctrl + K` 全局搜索与服务端跨页排序；支持 **Caddy 独立容器部署（`make web-up`）** 与 **Go 单二进制内嵌发布（`make build-embed-ui`）**。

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
http/                   HTTP 接口联调示例（rbac.http / clusters.http / workloads.http / resources.http / governance.http / tasks.http / ai.http / resource-catalog.http / health.http）
```

## 开发规范文档

- [AI 协作总入口](./AGENTS.md)
- [后端开发规范与手册](./docs/ai/后端开发规范与手册.md)
- [前端开发规范与手册](./docs/ai/前端开发规范与手册.md)
- [RBAC 接口与运维说明](./docs/RBAC接口与运维.md)

## 核心 API 索引

完整请求示例见 [http/rbac.http](./http/rbac.http)、[http/clusters.http](./http/clusters.http)、[http/workloads.http](./http/workloads.http)、[http/resources.http](./http/resources.http)、[http/governance.http](./http/governance.http) 与 [http/resource-catalog.http](./http/resource-catalog.http)：

- **角色集群与命名空间数据权限**（`rbac.roles.read` / `rbac.roles.write`）
  - `GET / PUT /api/v1/rbac/roles/:roleId/cluster-scopes`：配置角色可读写/只读的集群与 Namespace 白名单（空规则默认不限范围，`superadmin` 始终不受限）
- **集群纳管、节点运维与实时指标**（`clusters.read` / `clusters.write`）
  - `POST /api/v1/clusters/test-connection`：KubeConfig 安全校验与连通性预检
  - `GET /api/v1/clusters` · `POST /api/v1/clusters`：集群分页查询、全局容量统计与直连导入（AES-256-GCM 凭证加密）
  - `GET /api/v1/clusters/:clusterId` · `PATCH /api/v1/clusters/:clusterId` · `DELETE /api/v1/clusters/:clusterId`：集群详情、更新与软删除
  - `PUT /api/v1/clusters/:clusterId/credential` · `POST /api/v1/clusters/:clusterId/sync`：凭证轮换与手动同步
  - `GET /api/v1/clusters/:clusterId/diagnostics`：集群综合健康诊断（APIServer `/readyz?verbose`、客户端证书到期预警、CoreDNS/MetricsServer/GatewayAPI/默认存储类、Kubelet 版本偏差与资源超售）
  - `GET /api/v1/clusters/:clusterId/events`：全集群跨命名空间事件中心（支持按命名空间、资源类型、Warning/Normal 与关键字筛选）
  - `GET /api/v1/clusters/:clusterId/nodes` · `GET /api/v1/clusters/:clusterId/nodes/:nodeName` · `GET /api/v1/clusters/:clusterId/metrics/nodes`：节点列表、完整详情（含 GPU/大页扩展资源、挂载卷、缓存镜像与 YAML）及 Metrics Server 水位
  - `GET .../nodes/:nodeName/events` · `GET .../drain-preview` · `PUT .../nodes/:nodeName/yaml`（支持 `?dry_run=true`）：节点事件、排空前 PDB/Pod 预评估与 YAML 更新
  - `PUT /api/v1/clusters/:clusterId/nodes/:nodeName/cordon` · `POST .../drain` · `PATCH .../metadata`：节点封锁/恢复、驱逐与标签/注解/污点维护
  - `GET / DELETE /api/v1/clusters/:clusterId/nodes/:nodeName/ssh/profile` · `POST .../ssh/reset-host-key`（TOFU 指纹重置）· `WS GET .../ssh` · 宿主机文件运维（`GET .../ssh/files`、`read`、`upload`、`download`、`archive`、`mkdir`、`rename`、`write`、`DELETE`）
  - `POST /api/v1/auth/ws-ticket`：签发一次性 WebSocket 鉴权票据（用于节点 WebSSH、Pod Exec、Pod 实时日志流、端口转发）
- **集群原生 Namespace、配额与 PSA 安全准入**（`namespaces.read` / `namespaces.write`）
  - `GET / POST /api/v1/clusters/:clusterId/namespaces`：查询原生命名空间与配额使用率、创建命名空间
  - `GET / PATCH / DELETE /api/v1/clusters/:clusterId/namespaces/:name`：命名空间详情（完整 LimitRange、对象/存储/GPU 配额、Finalizers/Conditions 与 PSA 标签）
  - `GET .../summary` · `PUT .../yaml`（支持 `?dry_run=true`）· `PUT .../psa` · `PUT .../quota`：命名空间资源摘要、YAML 更新、Pod Security Admission 策略与受管配额维护
- **工作负载、Pod 诊断与 Apply YAML**（`workloads.read` / `workloads.write`，`apply-yaml` 按 YAML 实际 GVK 逐项校验写权限）
  - `POST /api/v1/clusters/:clusterId/apply-yaml`：多文档 YAML 预检（`dry_run`）与集群级应用（按资源 GVK 细分校验写权限，同时支撑可视化表单创建向导）
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/workloads/:kind` · `GET / GET .../topology / PUT .../yaml (dry_run) / DELETE .../:resourceName`：Deployment / StatefulSet / DaemonSet / Job / CronJob 查询、拓扑图、编辑与删除
  - `GET .../pods` · `GET .../events` · `GET .../logs` · `GET .../cronjobs/:name/jobs` · `PATCH .../quick-update` · `POST .../jobs/:name/rerun` · `POST .../namespaces/:name/jobs/cleanup`
  - `PUT .../scale` · `POST .../restart` · `POST .../trigger` · `PUT .../suspend` · `GET .../revisions` · `POST .../rollback`：支持 Deployment、StatefulSet、DaemonSet 版本列表与回滚
  - `GET /api/v1/clusters/:clusterId/namespaces/:name/pods` · `GET / GET .../topology / DELETE .../:podName`（支持 `?force=true`）· `POST .../evict` · `POST .../force-delete` · `GET .../metrics/pods`
  - `GET .../:podName/logs` · `GET .../logs/download` · `WS GET .../:podName/logs/stream` · `WS GET .../:podName/exec` · `POST .../ephemeral-containers` · `WS GET .../port-forward` · `POST .../port-forward/http` · 容器文件操作（`files`、`read`、`upload`、`download`、`archive`、`mkdir`、`rename`、`write`、`DELETE`）· `GET .../events`
- **扩缩容、可用性、网络、配置、存储、K8s RBAC、集群治理、Helm 与 CRD 扩展**
  - **全量服务端跨页排序**：所有分页列表接口（集群、命名空间、工作负载、Pod、事件、网络/存储/配置/K8s RBAC/准入治理/Gateway API/CRD/Helm 等）统一支持 `sort_by` 与 `sort_order`（`asc` / `desc`）查询参数，在分页切片前完成全局排序
  - **全量 Dry-Run 支持**：所有 `PUT .../yaml` 端点均支持 `?dry_run=true` 查询参数或 JSON 请求体 `"dry_run": true`
  - `services` / `ingresses` / `networkpolicies` / `ingressclasses` / `endpointslices`（只读）：列表、详情、`PUT .../yaml` 与删除
  - **自动扩缩与可用性**：`hpas`、`pdbs`、`replicasets` CRUD 与 `PUT .../yaml`
  - **存储全家族**：`pvcs`（支持 `POST .../resize` 在线扩容）、`storageclasses`（支持 `POST .../set-default` 设为默认）、`pvs`、`volumesnapshots`（`GET .../volumesnapshot/status`）、`volumesnapshotclasses`、`csidrivers`
  - **Gateway API 原生支持**（自动探测 `gateway.networking.k8s.io` `v1` / `v1beta1`，适配 Envoy Gateway 等）：`GET .../gateway-api/status`、`gatewayclasses`、`gateways`、`httproutes`、`grpcroutes`、`tcproutes`、`tlsroutes`、`referencegrants`、`backendtlspolicies` 完整 CRUD
  - `configmaps` / `secrets`：列表、详情、`GET .../references` 引用反查、`PUT .../data`（含二进制键）、YAML 更新与删除；Secret 支持脱敏查看、X.509/Docker 凭证解析与显式审计解密（`POST .../reveal`）
  - **K8s 原生 RBAC 与准入治理**：`serviceaccounts`、`roles`、`clusterroles`、`rolebindings`、`clusterrolebindings`、`resourcequotas`、`limitranges`、`priorityclasses`、`runtimeclasses`、`leases`、`mutatingwebhookconfigurations`、`validatingwebhookconfigurations`
  - **Helm Releases 管理**：`GET .../helm-releases`、`GET .../:releaseName`（Values/Defaults/Manifest/托管资源）、`GET .../history`、`POST .../rollback`、`DELETE .../:releaseName`
  - `GET /api/v1/clusters/:clusterId/crds` · `GET / DELETE .../:crdName`（OpenAPI Schema 与打印列）· `GET .../:crdName/objects` · `GET / GET .../topology / PUT .../yaml / DELETE .../:objectName`
- **高危终端、调试与文件传输细粒度权限**（`nodes.ssh` / `pods.exec`）
  - 节点 WebSSH、SSH 凭证（HostKey TOFU 指纹校验）及宿主机文件传输受 `nodes.ssh` 独立守卫；Pod Web Terminal、临时调试容器（`ephemeral-containers`）、端口转发与容器文件操作受 `pods.exec` 独立守卫
- **异步任务中心**（`clusters.read` / `clusters.write` / 按 GVK 鉴权，详见 [http/tasks.http](./http/tasks.http)）
  - `GET /api/v1/tasks` · `GET /api/v1/tasks/:taskId`：异步任务分页筛选与执行详情查询
  - `POST /api/v1/tasks/node-drain` · `POST /api/v1/tasks/apply-yaml`（按 YAML 资源 GVK 逐项校验写权限）· `POST /api/v1/tasks/cluster-sync`：基于 PGMQ/RabbitMQ 队列异步提交耗时运维任务（HTTP `202 Accepted`，返回 `task_id`）
- **平台统一 MCP 接口与内置一体化 AI 自主运维助手**（`ai.use` / `ai.config.write`，详见 [docs/ai-agent架构与接口设计.md](./docs/ai-agent架构与接口设计.md) 与 [http/ai.http](./http/ai.http)）
  - `POST /api/v1/mcp`：平台 Streamable HTTP MCP Server，按当前用户 RBAC 权限动态裁剪暴露 **78** 个运维工具（覆盖集群健康诊断、跨命名空间/节点事件、节点排空预检、全类型工作负载与回滚/Job 运维、存储与快照、HPA/PDB/网络/Gateway API/K8s RBAC/准入治理、CRD、Helm Releases、多文档 YAML 预检与应用、SSH/Pod 文件与命令排查等），附带 `ToolAnnotations` 风险分级与 AI 审计标记（`execution_source=ai`）
  - 一体化内置于 `cmd/server`（共享主库 `aero_kube` + 裁剪版 Google ADK-Go + OpenAI 兼容协议模型适配 + 进程内直调 MCP）：提供 `/api/v1/ai/runtime`、`/api/v1/ai/sessions`、后台异步 `/runs` & SSE `/events`、对话内联审批 `/approvals/:id/decision`、以及系统配置页 `/config/models` 与 `/config/policy`
- **扩展资源配置目录与异构资源全链路可视化**（`settings.resources.write`，详见 [http/resource-catalog.http](./http/resource-catalog.http)）
  - PostgreSQL 持久化扩展资源目录（`extended_resource_definitions`），内置 48+ 国内外主流资源定义（覆盖 NVIDIA/AMD/Intel/华为昇腾/寒武纪/燧原/天数/摩尔线程/海光/沐曦/HAMi vGPU/ACK 共享 GPU/TKE qGPU/TPU/Neuron/Gaudi/FPGA 异构算力、RDMA/Mellanox/RoCE/SR-IOV/ENI/EFA/Multus 网络设备、大页内存、临时/本地存储），支持在系统配置页增删改、启停与一键恢复内置默认（`/api/v1/resource-catalog`）
  - 贯通集群详情、节点列表（按需浮现异构汇总条与一键筛选）、节点详情（按分类分组的槽位格/进度条矩阵、节点标签自动识别卡型号、节点内 Pod 扩展占用透出）、Pod/工作负载详情（容器级全部扩展资源 Req/Lim 与网络带宽/Multus 多网卡视图）及命名空间配额（支持从目录快选配置任意扩展资源配额 `extended_hard` 并展示全量 `extended_quotas`）
