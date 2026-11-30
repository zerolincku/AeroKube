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

# 启动控制面服务（默认监听 :8080）
make run
```

健康与就绪检查：

```bash
curl -fsSL http://127.0.0.1:8080/healthz
curl -fsSL http://127.0.0.1:8080/readyz
```

### 3. 启动前端控制台

```bash
make web-install
make web-dev
```

默认开发服务器会将 `/api` 代理至 `http://127.0.0.1:8080`（可通过 `BACKEND_URL=http://127.0.0.1:18080 make web-dev` 覆盖）。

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
http/                   HTTP 接口联调示例（rbac.http）
```

## 开发规范文档

- [AI 协作总入口](./AGENTS.md)
- [后端开发规范与手册](./docs/ai/后端开发规范与手册.md)
- [前端开发规范与手册](./docs/ai/前端开发规范与手册.md)
- [RBAC 接口与运维说明](./docs/RBAC接口与运维.md)

## 核心 API 索引（一期：多集群与原生命名空间）

完整请求示例见 [http/clusters.http](./http/clusters.http) 与 [http/rbac.http](./http/rbac.http)：

- **集群纳管与节点查询**（`clusters.read` / `clusters.write`）
  - `POST /api/v1/clusters/test-connection`：KubeConfig 安全校验与连通性预检
  - `GET /api/v1/clusters`：集群分页查询与全局容量统计
  - `POST /api/v1/clusters`：直连模式接入新集群（AES-256-GCM 凭证加密存储）
  - `GET /api/v1/clusters/:clusterId`：集群详情与水位快照
  - `PATCH /api/v1/clusters/:clusterId`：更新集群信息或启停巡检
  - `PUT /api/v1/clusters/:clusterId/credential`：轮换集群连接凭证
  - `POST /api/v1/clusters/:clusterId/sync`：手动触发即时同步
  - `DELETE /api/v1/clusters/:clusterId`：软删除解除纳管
  - `GET /api/v1/clusters/:clusterId/nodes`：实时查询集群节点列表与资源水位
- **集群原生 Namespace 与配额管理**（`namespaces.read` / `namespaces.write`）
  - `GET /api/v1/clusters/:clusterId/namespaces`：查询原生命名空间列表与实时配额使用率
  - `POST /api/v1/clusters/:clusterId/namespaces`：创建原生命名空间（支持同步配置 ResourceQuota）
  - `GET /api/v1/clusters/:clusterId/namespaces/:name`：查看命名空间详情、配额与干净 YAML
  - `PATCH /api/v1/clusters/:clusterId/namespaces/:name`：更新中文别名、备注与 Labels
  - `PUT /api/v1/clusters/:clusterId/namespaces/:name/quota`：维护受管 ResourceQuota 与 LimitRange
  - `DELETE /api/v1/clusters/:clusterId/namespaces/:name`：删除非系统保护命名空间
