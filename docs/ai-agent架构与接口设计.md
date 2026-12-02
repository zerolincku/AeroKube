# AeroKube AI 自主运维助手架构与接口设计

> 本文档定义 AeroKube AI 自主运维助手（`ai-agent`）的完整技术架构、目录隔离方案、平台 MCP 接口契约、独立数据库模型、三档安全护栏、审计 AI 徽章机制与前端交互规范，作为后续分阶段落地的实施基准。

---

## 1. 目标定位与核心原则

AeroKube AI 助手定位为**具备自主排障与受控运维执行能力的云原生智能体**，遵循以下 7 项核心设计原则：

1. **代码与依赖物理隔离**：AI 服务作为独立 Go Module 置于仓库顶层 `ai-agent/` 目录（与 `web/` 同级对称），拥有独立的 `go.mod`、`Dockerfile`、`configs/` 与 `db/migrations/`，不向主控制面 `cmd/server` 引入任何 AI SDK 依赖。
2. **数据库物理隔离**：AI 服务使用独立 PostgreSQL 数据库（默认 `aero_kube_ai`），不直连主业务库 `aero_kube`，避免长对话与工具调用日志膨胀影响核心业务库性能。
3. **统一经由平台 MCP 接口执行**：AI 的所有查询与写操作一律通过平台暴露的 **Streamable HTTP MCP Server**（`/api/v1/mcp`）执行，AI 服务不接触 `kubeconfig_encrypted`，也不直连 K8s APIServer。
4. **严格同权（Zero Privilege Escalation）**：AI 每次调用平台 MCP 时透传当前用户的 `Authorization: Bearer <token>`，100% 复用主控制面的 RBAC 权限码与角色级集群/Namespace 数据范围白名单（`rbac_role_cluster_scopes`）。
5. **三档执行策略护栏**：支持 `read_only`（只读）、`approval`（审核）、`full`（完全权限）三种执行模式，结合平台上限与环境约束，在 Google ADK-Go 的 `BeforeToolCallback` 中硬拦截。
6. **防伪造合规审计与 AI 徽章**：通过服务间 HMAC 签名头标记 AI 来源，主业务库 `rbac_audit_logs` 记录**真实操作人**与 `execution_source = 'ai'`，前端审计日志页展示专属 **AI 徽章**。
7. **极简克制的前端形态**：不新增 AI 对话页或 AI 审核页；AI 助手统一采用**全局悬浮气泡 → 侧边栏 → 全屏**形态，支持收起/切页/刷新后后台持续执行，审批提示直接以**AI 对话窗口内联审批卡片**呈现（不弹独立全局模态框打断用户）；同时在侧边栏治理分组下提供一个统一的**系统配置（System Settings）**页面，承载**模型配置**与 AI 安全策略上限配置。

---

## 2. 总体系统架构与目录结构

### 2.1 系统交互拓扑

```mermaid
flowchart LR
    UI["Web 控制台\n悬浮气泡 / 侧边栏 / 全屏 / 对话内联审批 / AI 审计徽章"]
    AI["独立服务: ai-agent\nGoogle ADK-Go + MCP Client + 策略/审批 + 后台 Run"]
    AIDB[("独立库: aero_kube_ai\n会话 / Run 事件 / 审批单 / 模型与策略")]
    MCP["平台 MCP 端点\naero-kube-server /api/v1/mcp"]
    AUTH["主控制面鉴权与业务层\nRBAC + Cluster Scopes + ClusterService + Audit"]
    MAINDB[("主业务库: aero_kube\nRBAC / 集群 / 审计日志")]
    K8S["多集群 Kubernetes"]

    UI -->|"Bearer Token + REST / SSE"| AI
    AI -->|"读写会话 / Run / 审批 / 配置"| AIDB
    AI -->|"1. 身份校验: GET /api/v1/auth/me"| AUTH
    AI -->|"2. Streamable HTTP MCP\nBearer Token + HMAC AI 签名头"| MCP
    MCP --> AUTH
    AUTH --> MAINDB
    AUTH --> K8S
```

### 2.2 仓库目录拆分

```text
aero-kube/
├── cmd/server/                   # 控制面主服务（保持现有结构）
├── internal/
│   ├── mcpserver/                # 【新增】平台 MCP Server（Streamable HTTP，按接口依赖 Service）
│   ├── middleware/
│   │   └── ai_signature.go       # 【新增】HMAC-SHA256 AI 调用来源验签中间件
│   └── ...
├── db/migrations/                # 主业务库迁移（新增审计 execution_source 字段与 AI 权限码）
├── docker/postgres/initdb/
│   ├── 001_enable_pgmq.sql
│   └── 002_create_ai_db.sql      # 【新增】本地开发自动初始化 aero_kube_ai 独立库
├── ai-agent/                     # 【新增】独立 AI 自主运维服务（独立 Go Module）
│   ├── go.mod                    # module aero-kube/ai-agent (google.golang.org/adk/v2)
│   ├── go.sum
│   ├── Dockerfile                # 独立镜像构建
│   ├── configs/
│   │   └── config.yaml.example
│   ├── db/
│   │   └── migrations/           # aero_kube_ai 独立迁移文件
│   ├── cmd/ai-agent/
│   │   └── main.go               # 独立进程入口（默认监听 :8091）
│   └── internal/
│       ├── app/                  # 依赖装配、Gin 路由、优雅退出
│       ├── config/               # Viper 配置（环境变量前缀 AI_AGENT_）
│       ├── auth/                 # 调用控制面 /api/v1/auth/me 校验身份与短 TTL 缓存
│       ├── llm/                  # OpenAI 兼容协议 model.LLM 适配器（统一支持 OpenAI/DeepSeek/Qwen/vLLM/Ollama，无 Gemini 依赖）
│       ├── mcpclient/            # MCP Streamable HTTP Client + 动态 Token/HMAC Header 注入
│       ├── policy/               # 三档执行策略引擎 + ADK BeforeToolCallback 拦截器
│       ├── approval/             # 人工审批状态机（创建 / 校验 / 批准恢复 / 驳回 / 过期）
│       ├── runner/               # 后台 Run 调度、独立 Context 管理、事件流落库与 Pub/Sub 广播
│       ├── engine/               # 裁剪版 ADK-Go Agent 编排与 System Prompt 模板
│       ├── store/                # PostgreSQL 数据访问层（pgx/v5）
│       └── handler/              # REST + SSE 接口处理器（/api/v1/ai/*）
└── web/src/
    ├── api/modules/ai.ts         # 【新增】AI 会话 / Run SSE / 审批 / 策略与模型配置 API
    ├── store/slices/aiSlice.ts   # 【新增】全局持久化 AI 状态（形态 / 后台 Run / 待审批队列）
    ├── components/ai/            # 【新增】悬浮气泡、侧边栏/全屏容器、对话内联审批卡片、AiSourceBadge
    └── pages/settings/           # 【新增】系统配置页面（含「模型配置」「AI 执行策略」Tab）
```

### 2.3 现有工程配置协同

- **`.go-arch-lint.yml`**：
  - `excludeFiles` 增加 `"^.*ai-agent/.*"`（与排除 `web/` 一致），保持主控制面架构门禁独立；
  - `components` 增加 `mcpserver: { in: internal/mcpserver }`，约束其仅可依赖 `model`、`response`、`middleware`（通过接口由 `internal/app/wire.go` 注入 `ClusterService` 与 `RBACService`）。
- **`Makefile`**：新增 `ai-dev`、`ai-build`、`ai-test`、`ai-verify`、`ai-dev-db` 目标。
- **前端统一入口代理**：开发期 Vite 代理与生产期 Caddy/Nginx 将 `/api/v1/ai/*` 转发至 `ai-agent`（如 `http://127.0.0.1:8091`），其余 `/api/*` 保持转发至 `aero-kube-server`，前端同源免 CORS。

---

## 3. 身份鉴权、同权透传与防伪造 AI 审计协议

### 3.1 身份校验与平台权限码

`ai-agent` 不直接访问主库 `rbac_sessions`，通过调用主控制面 `GET /api/v1/auth/me` 完成实时认证：

1. 前端请求 `ai-agent` 时携带原有 `Authorization: Bearer <opaque-session-token>`。
2. `ai-agent` 认证中间件以 Token 的 SHA-256 摘要作为键，先查本地短 TTL 内存缓存（默认 `5s`），未命中时携带该 Token 请求主控制面 `GET /api/v1/auth/me`。
3. 校验失败返回 `401 Unauthorized`；校验成功得到用户 `id`、`username`、`display_name`、`roles` 与 `permissions`。

主业务库新增 2 个内置 RBAC 权限码（默认授予 `superadmin`）：

| 权限码 | 说明 |
| :--- | :--- |
| `ai.use` | 允许使用 AI 运维助手（发起对话、执行权限范围内的运维操作与审批） |
| `ai.config.write` | 允许配置 AI 大模型供应商、API Key 及平台/环境级最高执行模式上限 |

### 3.2 服务间 HMAC 签名协议（防伪造 AI 来源）

为防止普通客户端自行伪造 HTTP Header 篡改审计来源，主控制面与 `ai-agent` 配置同一把共享密钥（`AI_BRIDGE_SHARED_SECRET`，32+ 字节随机串，生产模式必填）。

`ai-agent` 通过 MCP 调用主控制面时，在 HTTP 请求头中注入：

| Header | 说明 |
| :--- | :--- |
| `Authorization` | `Bearer <user-session-token>`（当前操作用户的真实会话令牌） |
| `X-Aero-AI-Session` | AI 会话 ID（UUID） |
| `X-Aero-AI-Run` | 当前后台执行 Run ID（UUID） |
| `X-Aero-AI-Approval` | 审批单 ID（仅审核模式批准后执行时携带，否则为空） |
| `X-Aero-AI-Mode` | 当前执行模式：`read_only` / `approval` / `full` |
| `X-Aero-AI-Tool` | 调用的 MCP 工具名（如 `scale_workload`） |
| `X-Aero-AI-Timestamp` | Unix 秒级时间戳（允许 ±60s 时钟漂移，防重放） |
| `X-Aero-AI-Signature` | `HMAC-SHA256(shared_secret, canonical_string)` 的 Hex 编码 |

签名原文 `canonical_string`（换行符 `\n` 拼接）：

```text
{timestamp}
{sha256_hex(bearer_token)}
{session_id}
{run_id}
{approval_id}
{mode}
{tool_name}
```

主控制面 `middleware.AISignature(sharedSecret)` 校验逻辑：
- 若请求未携带 `X-Aero-AI-Signature`，按普通人工请求处理（`execution_source = "human"`）；
- 若携带了签名且时间戳在 ±60s 内、HMAC 比对通过（`hmac.Equal`），将 `model.AIContext` 写入 `ctx`；
- 若携带了签名但验签失败或超时，直接拒绝请求（`403 FORBIDDEN`），防止伪造。

### 3.3 主业务库审计改造与 AI 徽章规范

主业务库新增迁移（通过 `make new-migration name=add_audit_execution_source` 创建）：

```sql
ALTER TABLE rbac_audit_logs
  ADD COLUMN execution_source varchar(16) NOT NULL DEFAULT 'human'
    CHECK (execution_source IN ('human', 'ai', 'mcp'));

CREATE INDEX idx_rbac_audit_logs_execution_source
  ON rbac_audit_logs (execution_source, id DESC);
```

- **记录规则**：
  - `actor_id` 始终记录**触发操作的真实用户 ID**；
  - 经由 `ai-agent` 验签调用的写操作/高危读操作写入 `execution_source = 'ai'`；
  - 未来外部 MCP 客户端（无 `ai-agent` 签名）经 `/api/v1/mcp` 执行的操作写入 `execution_source = 'mcp'`；
  - `details` JSONB 中自动追加 `ai` 字段：
    ```json
    {
      "ai": {
        "session_id": "550e8400-e29b-41d4-a716-446655440000",
        "run_id": "660e8400-e29b-41d4-a716-446655440001",
        "approval_id": "770e8400-e29b-41d4-a716-446655440002",
        "mode": "approval",
        "tool": "scale_workload"
      }
    }
    ```
- **审计查询增强**：`GET /api/v1/rbac/audit-logs` 新增可选查询参数 `execution_source=human|ai|mcp`，响应 DTO `RBACAudit` 新增 `execution_source` 字段。
- **前端展示**：在 `web/src/pages/rbac/Audits.tsx` 中，当 `execution_source === 'ai'` 时，在操作人姓名旁渲染专属 **AI 徽章**（`<AiSourceBadge />`），悬停或展开详情可查看对应的执行模式、工具名、Session ID 与审批单 ID；筛选栏新增「来源：全部 / 人工 / AI」下拉项。

---

## 4. 平台 MCP Server 设计（主控制面）

### 4.1 协议与路由

- **SDK**：使用官方 `github.com/modelcontextprotocol/go-sdk`（与 ADK-Go `mcptoolset` 同源）。
- **端点**：`POST /api/v1/mcp`、`GET /api/v1/mcp`、`DELETE /api/v1/mcp`（Streamable HTTP 传输规范）。
- **中间件链**：`RBACAuth` → `AISignature` → `MCPHandler`。
- **视野级权限裁剪**：在响应 MCP `tools/list` 时，依据当前认证用户的权限集合动态过滤工具列表——用户无权调用的工具不会暴露给模型，避免无效调用。

### 4.2 工具风险注解规范（MCP `ToolAnnotations`）

每个 MCP 工具在注册时必须显式声明 `Annotations` 与所需权限码，`ai-agent` 的策略引擎直接依据注解判定放行或拦截：

- **只读工具（`read`）**：`readOnlyHint: true`, `destructiveHint: false`
- **常规写工具（`write`）**：`readOnlyHint: false`, `destructiveHint: false`
- **高危/破坏性工具（`destructive`）**：`readOnlyHint: false`, `destructiveHint: true`

### 4.3 首批 MCP 工具清单

#### A. 只读诊断工具（Phase 1）

| MCP Tool 名称 | 映射能力 | 所需权限码 | 风险等级 |
| :--- | :--- | :--- | :--- |
| `list_clusters` | 集群列表与全局容量概览 | `clusters.read` | `read` |
| `get_cluster` | 单个集群详情与状态 | `clusters.read` | `read` |
| `list_nodes` | 集群节点列表与污点/标签 | `clusters.read` | `read` |
| `get_node_metrics` | 节点 Metrics Server 实时水位 | `clusters.read` | `read` |
| `list_namespaces` | 命名空间列表与配额使用率 | `namespaces.read` | `read` |
| `get_namespace` | 命名空间详情与配额配置 | `namespaces.read` | `read` |
| `list_workloads` | Deployment/StatefulSet/DaemonSet/Job/CronJob 列表 | `workloads.read` | `read` |
| `get_workload` | 工作负载详情与 YAML | `workloads.read` | `read` |
| `get_workload_topology` | 工作负载资源关系拓扑图 | `workloads.read` | `read` |
| `list_deployment_revisions` | Deployment 历史版本列表 | `workloads.read` | `read` |
| `list_pods` | Pod 列表（支持状态/关键词筛选） | `workloads.read` | `read` |
| `get_pod` | Pod 详情与容器状态 | `workloads.read` | `read` |
| `get_pod_topology` | Pod 资源关系拓扑图 | `workloads.read` | `read` |
| `get_pod_logs` | Pod 容器日志（支持 `tail_lines` / `previous`） | `workloads.read` | `read` |
| `get_pod_metrics` | Namespace 下 Pod 实时指标 | `workloads.read` | `read` |
| `list_events` | Namespace/Pod 相关 K8s Events | `workloads.read` | `read` |
| `list_resources` | Service / Ingress / ConfigMap / Secret(脱敏) / PVC / StorageClass 列表 | `resources.read` | `read` |
| `get_resource` | 指定资源详情与 YAML（Secret 默认脱敏，不自动明文解密） | `resources.read` | `read` |
| `list_crds` / `list_custom_objects` | CRD 及自定义资源查询 | `resources.read` | `read` |
| `dry_run_apply_yaml` | 多文档 YAML 预检（强制 `dry_run=true`） | `workloads.write` | `read` |

#### B. 受控运维写工具（Phase 2）

| MCP Tool 名称 | 映射能力 | 所需权限码 | 风险等级 |
| :--- | :--- | :--- | :--- |
| `scale_workload` | 工作负载扩缩容 | `workloads.write` | `write` |
| `restart_workload` | 工作负载滚动重启 | `workloads.write` | `write` |
| `suspend_workload` | 暂停/恢复 CronJob 或工作负载 | `workloads.write` | `write` |
| `trigger_cronjob` | 手动触发一次 CronJob | `workloads.write` | `write` |
| `rollback_deployment` | 回滚 Deployment 到指定版本 | `workloads.write` | `write` |
| `cordon_node` | 节点封锁 / 恢复调度 | `clusters.write` | `write` |
| `update_configmap_data` | 更新 ConfigMap 键值 | `resources.write` | `write` |
| `delete_pod` | 重建/删除单个 Pod | `workloads.write` | `destructive` |
| `delete_workload` | 删除工作负载 | `workloads.write` | `destructive` |
| `drain_node` | 驱逐节点上的工作负载 | `clusters.write` | `destructive` |
| `apply_cluster_yaml` | 正式应用多文档 YAML | `workloads.write` | `destructive` |
| `delete_resource` | 删除 Service/Ingress/ConfigMap/Secret/PVC/CR | `resources.write` | `destructive` |

> **安全约束**：`nodes.ssh`（宿主机 SSH）、`pods.exec`（容器交互 Shell）、`resources.secrets.read`（Secret 明文解密）在初期**不暴露为 AI MCP 工具**，防止敏感凭据泄露进大模型上下文。

---

## 5. AI 引擎（Google ADK-Go）、三档策略与后台执行设计

### 5.1 ADK-Go 裁剪策略与 OpenAI 协议模型适配

- **ADK-Go 最小化裁剪原则**（严格按需引入子包，避免臃肿依赖与二进制膨胀）：
  - **仅保留核心子包**：`agent`、`agent/llmagent`、`runner`、`session`、`model`、`tool`、`tool/mcptoolset`（以及基础消息类型定义）。
  - **明确裁剪/禁止引入**：`model/gemini`、`tool/geminitool`、`server/adkrest`、内置 Web Dev UI、`cmd/launcher`、A2A（Agent-to-Agent）、Vertex AI / GCP Telemetry 与云端 Artifact/Memory 集成、Eval 评测套件等无关模块。
  - **收益**：`ai-agent` 仅复用 ADK-Go 轻量且稳定的 Agent 执行循环、`BeforeToolCallback` 护栏与官方 `mcptoolset` 协议栈，剔除云厂商绑定，保持镜像和二进制精简可控。
- **统一 OpenAI 协议模型层（`ai-agent/internal/llm/`）**：
  - **不集成 Gemini 私有协议**，统一通过自研轻量 **OpenAI Chat Completions 兼容协议适配器**实现 ADK-Go 的 `model.LLM` 接口（`Name()` + `GenerateContent(...) iter.Seq2[*model.LLMResponse, error]`），支持流式输出（SSE）与标准 `tool_calls` 往返；
  - 天然兼容 OpenAI、DeepSeek、Qwen、vLLM、Ollama、OneAPI / LiteLLM 及企业内网私有大模型网关；
  - 模型 API Key 使用 AES-256-GCM 加密落库（`AI_AGENT_ENCRYPTION_KEY`，release 模式必填）。
- **Agent 编排**：
  - Phase 1/2 采用单一强指令主控 `llmagent`（内置 K8s 排障 SOP：先查拓扑/状态 → 查 Events → 查 Logs/Metrics → 给结论或变更方案），降低首字延迟与 Token 消耗；
  - Phase 3 按需演进为 Multi-Agent（诊断 Sub-Agent + 变更验证 Sub-Agent：写操作完成后自动轮询 Pod Ready 与 Events 做闭环验收）。

### 5.2 三档执行策略矩阵与 `BeforeToolCallback` 护栏

最终生效模式由 **平台级全局上限 ∩ 目标集群环境上限 ∩ 当前会话选择** 取最严格值决定：

| 生效模式 | `read` 工具 | `write` 工具 | `destructive` 工具 |
| :--- | :--- | :--- | :--- |
| **`read_only`（只读）** | 自动执行 | 直接拦截并告知模型“当前为只读模式” | 直接拦截并告知模型“当前为只读模式” |
| **`approval`（审核）** | 自动执行 | **挂起并创建审批单**，在对话窗口内呈现审批卡片等待批准 | **挂起并创建审批单**（YAML 类附带 DryRun 预检结果），在对话窗口内呈现审批卡片等待批准 |
| **`full`（完全权限）** | 自动执行 | 自动执行（受单 Run 最大写次数熔断） | 自动执行（平台策略可单独配置“高危操作始终需审核”开关） |

> **安全兜底**：管理员可在策略配置中为 `prod` 环境集群设置最高允许模式（例如默认锁定 `prod` 最高仅允许 `approval`，禁止开启 `full`）。

### 5.3 人工审批（HITL）暂停与恢复闭环

不依赖实验性的内存态 Tool Confirmation，而是由 `ai-agent` 独立数据库持久驱动：

1. **拦截与挂起**：ADK-Go 调用 `BeforeToolCallback` 时，若策略判定需要审批：
   - 计算 `args_hash = sha256(canonical_json(args))`；
   - 若工具为 `apply_cluster_yaml`，自动先调用一次 `dry_run_apply_yaml` 获取预检变更摘要附入审批单；
   - 向 `ai_approvals` 写入 `status = 'pending'` 记录（默认 15 分钟过期）；
   - 将当前 `ai_runs.status` 更新为 `waiting_approval`，向事件流写入 `approval_required` 事件；
   - `BeforeToolCallback` 返回特定哨兵错误中断当前 ADK 步进，释放 goroutine。
2. **用户决策（对话内联审批卡片）**：
   - 用户点击「批准」→ 调用 `POST /api/v1/ai/approvals/:approvalId/decision`（`decision: "approve"`）；
   - 服务端校验：当前登录用户 == 审批单所属 `user_id`（防越权代批）、审批单未过期、状态为 `pending`；
   - 使用审批人**本次请求携带的最新 `Bearer Token`** + 携带 `X-Aero-AI-Approval: <approvalId>` 的 HMAC 签名，通过 MCP 直接执行该工具；
   - 将工具执行结果（或用户的「驳回」原因）作为该 ToolCall 的 `FunctionResponse` 写回会话上下文，并自动启动新一段后台续跑，让 ADK-Go 基于执行结果继续分析或向用户汇报。

### 5.4 后台持续执行与 SSE 断线续传

```mermaid
sequenceDiagram
    participant UI as Web (悬浮气泡/侧边栏/全屏)
    participant API as ai-agent HTTP/SSE
    participant Runner as 后台 Run 协程 (独立 Context)
    participant DB as aero_kube_ai

    UI->>API: POST /api/v1/ai/sessions/:id/runs
    API->>DB: INSERT ai_runs (status=running)
    API-->>Runner: 启动后台协程（绑定超时 + cancel 句柄，不绑定 HTTP ctx）
    API-->>UI: 202 Accepted { run_id }

    UI->>API: GET /api/v1/ai/runs/:runId/events?after_seq=0 (SSE)
    Runner->>DB: 顺序写入 ai_run_events (seq=1,2,3...)
    Runner-->>API: 内存 Pub/Sub 广播
    API-->>UI: 实时推送 SSE 事件

    Note over UI: 用户收起气泡 / 切换路由 / 刷新页面
    Note over Runner: 后台继续推理与调用 MCP 工具，不受影响
    UI->>API: 重连 GET /api/v1/ai/runs/:runId/events?after_seq=3
    API->>DB: 补发 seq > 3 的历史事件，再无缝衔接实时流
```

- **熔断保护**：单次 Run 默认限制最大步数 `max_steps = 15`、单 Run 最大写操作数 `max_write_calls = 5`、单 Run 总超时 `5m`，防止模型死循环。
- **显式取消**：用户点击停止按钮调用 `POST /api/v1/ai/runs/:runId/cancel`，触发对应后台 Context 的 `cancel()` 并落库 `status = 'cancelled'`。

---

## 6. 独立数据库设计（`aero_kube_ai`）

`ai-agent/db/migrations/000001_init_ai_agent.up.sql` 核心表结构：

```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. 模型配置（统一 OpenAI 兼容协议，由具备 ai.config.write 权限的管理员在「系统配置」页维护）
CREATE TABLE ai_model_configs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name varchar(128) NOT NULL,
  protocol varchar(32) NOT NULL DEFAULT 'openai' CHECK (protocol IN ('openai')),
  base_url text NOT NULL,
  model_name varchar(128) NOT NULL,
  api_key_encrypted bytea NOT NULL,
  temperature real NOT NULL DEFAULT 0.2,
  max_tokens integer NOT NULL DEFAULT 4096,
  is_default boolean NOT NULL DEFAULT false,
  enabled boolean NOT NULL DEFAULT true,
  updated_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX ai_model_configs_single_default_uidx
  ON ai_model_configs (is_default) WHERE is_default = true;

-- 2. 平台级执行安全策略（单行全局配置，id 固定为 'default'）
CREATE TABLE ai_policy_configs (
  id varchar(32) PRIMARY KEY DEFAULT 'default',
  default_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (default_mode IN ('read_only', 'approval', 'full')),
  max_allowed_mode varchar(16) NOT NULL DEFAULT 'full'
    CHECK (max_allowed_mode IN ('read_only', 'approval', 'full')),
  prod_max_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (prod_max_mode IN ('read_only', 'approval', 'full')),
  require_approval_for_destructive boolean NOT NULL DEFAULT true,
  max_steps_per_run integer NOT NULL DEFAULT 15,
  max_writes_per_run integer NOT NULL DEFAULT 5,
  approval_ttl_seconds integer NOT NULL DEFAULT 900,
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO ai_policy_configs (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

-- 3. AI 对话会话（逻辑关联主库用户 ID，无跨库外键）
CREATE TABLE ai_sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL,
  username varchar(128) NOT NULL,
  title varchar(256) NOT NULL DEFAULT '',
  execution_mode varchar(16) NOT NULL DEFAULT 'approval'
    CHECK (execution_mode IN ('read_only', 'approval', 'full')),
  model_config_id uuid REFERENCES ai_model_configs(id) ON DELETE SET NULL,
  context_cluster_id varchar(64) NOT NULL DEFAULT '',
  context_namespace varchar(64) NOT NULL DEFAULT '',
  last_run_status varchar(24) NOT NULL DEFAULT 'idle',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);

CREATE INDEX idx_ai_sessions_user_updated
  ON ai_sessions (user_id, updated_at DESC) WHERE deleted_at IS NULL;

-- 4. 会话消息历史（支撑 ADK Session 上下文重建与前端展示）
CREATE TABLE ai_messages (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id uuid,
  role varchar(16) NOT NULL CHECK (role IN ('user', 'assistant', 'tool')),
  content text NOT NULL DEFAULT '',
  tool_calls jsonb,
  tool_result jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_ai_messages_session_id ON ai_messages (session_id, id ASC);

-- 5. 后台异步执行 Run
CREATE TABLE ai_runs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  user_id uuid NOT NULL,
  execution_mode varchar(16) NOT NULL,
  status varchar(24) NOT NULL DEFAULT 'running'
    CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'cancelled')),
  error_message text NOT NULL DEFAULT '',
  step_count integer NOT NULL DEFAULT 0,
  write_count integer NOT NULL DEFAULT 0,
  started_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz
);

CREATE INDEX idx_ai_runs_session_started ON ai_runs (session_id, started_at DESC);
CREATE INDEX idx_ai_runs_user_active
  ON ai_runs (user_id, status) WHERE status IN ('running', 'waiting_approval');

-- 6. Run 增量事件流（支撑 SSE 断线续传与历史过程回放）
CREATE TABLE ai_run_events (
  id bigserial PRIMARY KEY,
  run_id uuid NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  seq integer NOT NULL,
  event_type varchar(32) NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (run_id, seq)
);

-- 7. 人工审批单
CREATE TABLE ai_approvals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id uuid NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id uuid NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  user_id uuid NOT NULL,
  tool_call_id varchar(128) NOT NULL,
  tool_name varchar(128) NOT NULL,
  risk_level varchar(16) NOT NULL CHECK (risk_level IN ('write', 'destructive')),
  cluster_id varchar(64) NOT NULL DEFAULT '',
  namespace varchar(64) NOT NULL DEFAULT '',
  summary text NOT NULL DEFAULT '',
  args jsonb NOT NULL DEFAULT '{}'::jsonb,
  args_hash varchar(64) NOT NULL,
  dry_run_preview text NOT NULL DEFAULT '',
  status varchar(16) NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'executed', 'failed')),
  decision_reason text NOT NULL DEFAULT '',
  decided_at timestamptz,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_ai_approvals_user_pending
  ON ai_approvals (user_id, created_at DESC) WHERE status = 'pending';
```

### 本地开发双库初始化

在 `docker/postgres/initdb/002_create_ai_db.sql` 中创建 `aero_kube_ai` 库；并在根目录 `Makefile` 提供幂等的 `make ai-dev-db` 目标（兼容已初始化过本地 `./data/postgres` 数据卷的开发者）。

---

## 7. HTTP & SSE 接口契约

所有接口统一挂载在 `/api/v1/ai` 前缀下，均需携带有效 `Authorization: Bearer <token>` 与 `ai.use` 权限（配置类接口需 `ai.config.write`）。

### 7.1 接口清单

| 方法 | 路径 | 权限 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/ai/runtime` | `ai.use` | 获取当前用户可用的 AI 运行态（是否已配置可用模型、策略上限、当前进行中 Runs 及待审批列表，用于页面初始化与悬浮气泡红点） |
| `GET` | `/api/v1/ai/sessions` | `ai.use` | 分页列出当前用户的历史会话 |
| `POST` | `/api/v1/ai/sessions` | `ai.use` | 创建新会话（指定初始 `execution_mode`、可选上下文 `cluster_id`/`namespace`） |
| `GET` | `/api/v1/ai/sessions/:sessionId` | `ai.use` | 获取会话详情、历史消息与最近一次 Run 状态 |
| `PATCH` | `/api/v1/ai/sessions/:sessionId` | `ai.use` | 修改会话标题、切换当前会话执行模式（`read_only`/`approval`/`full`）或更新上下文 |
| `DELETE` | `/api/v1/ai/sessions/:sessionId` | `ai.use` | 软删除会话（若存在运行中 Run 会先自动取消） |
| `POST` | `/api/v1/ai/sessions/:sessionId/runs` | `ai.use` | 提交用户消息并启动后台异步 Run，立即返回 `{ run_id, status }` |
| `GET` | `/api/v1/ai/runs/:runId/events?after_seq=0` | `ai.use` | 订阅指定 Run 的 SSE 实时事件流（支持断线重连续传） |
| `POST` | `/api/v1/ai/runs/:runId/cancel` | `ai.use` | 显式中止正在后台运行的 Run |
| `POST` | `/api/v1/ai/approvals/:approvalId/decision` | `ai.use` | 批准或驳回待审批操作（`{ "decision": "approve" | "reject", "reason": "" }`），批准后执行并自动恢复后台 Run |
| `GET` | `/api/v1/ai/config/policy` | `ai.use` | 查看平台级执行策略上限 |
| `PUT` | `/api/v1/ai/config/policy` | `ai.config.write` | 更新平台级执行策略上限与熔断阈值 |
| `GET` | `/api/v1/ai/config/models` | `ai.config.write` | 列出已配置的模型供应商（API Key 脱敏） |
| `POST` | `/api/v1/ai/config/models` | `ai.config.write` | 新增模型配置（加密存储 API Key） |
| `PATCH` | `/api/v1/ai/config/models/:modelId` | `ai.config.write` | 更新模型配置或设为默认 |
| `DELETE` | `/api/v1/ai/config/models/:modelId` | `ai.config.write` | 删除模型配置 |
| `POST` | `/api/v1/ai/config/models/:modelId/test` | `ai.config.write` | 测试大模型连通性 |

### 7.2 SSE 事件帧协议（`GET /api/v1/ai/runs/:runId/events`）

每条 SSE 消息包含递增 `id: <seq>`，前端断线重连时自动传 `after_seq=<last_seq>`：

| `event` 类型 | `data` JSON 示例 | 前端渲染行为 |
| :--- | :--- | :--- |
| `run_started` | `{"run_id":"...","mode":"approval"}` | 切换运行态，气泡开启执行脉冲 |
| `text_delta` | `{"delta":"正在检查 Pod 事件..."}` | 流式追加 Markdown 文本 |
| `tool_call` | `{"tool_call_id":"c1","tool":"get_pod_logs","risk":"read","args":{...}}` | 渲染可折叠工具调用卡片（执行中） |
| `tool_result` | `{"tool_call_id":"c1","tool":"get_pod_logs","ok":true,"summary":"获取 120 行日志"}` | 更新工具卡片为完成/失败状态 |
| `approval_required` | `{"approval_id":"a1","tool":"scale_workload","risk":"write","summary":"将 prod/api 副本数调整为 5","args":{...},"dry_run_preview":"","expires_at":"..."}` | 在 AI 对话流中内联渲染审批卡片；若当前处于收起态，点亮气泡待审批红点并弹出轻量 Toast（点击直接展开对话定位到审批卡片） |
| `approval_resolved` | `{"approval_id":"a1","status":"approved"}` | 更新审批卡片状态，恢复执行动画 |
| `run_completed` | `{"run_id":"...","step_count":4,"write_count":1}` | 结束流，若处于收起态弹出完成 Toast |
| `run_failed` | `{"run_id":"...","error":"..."}` | 展示错误提示，结束流 |
| `run_cancelled` | `{"run_id":"..."}` | 标记已停止，结束流 |

---

## 8. 前端交互与页面设计

整体遵循“**AI 交互与审批全部收敛在 AI 对话窗口内，仅新增一个统一的「系统配置」页面**”原则（不新增 AI 工作台页、AI 审核队列页，也不弹出独立的全局模态审批框）：

### 8.1 全局持久层挂载（`Layout.tsx` + `aiSlice.ts`）

- 登录后若 `can(identity, 'ai.use')`，在 `Layout.tsx` 根节点挂载 `<AiAssistantRoot />`，并在启动时请求 `GET /api/v1/ai/runtime` 恢复后台进行中的 Run 与未处理审批单。
- **三种视图形态**（存入 `aiSlice`，不随路由切换销毁）：
  1. **悬浮气泡（`minimized`）**：固定右下角，支持显示后台运行脉冲与待审批数量角标；点击展开为侧边栏。
  2. **侧边栏（`drawer`）**：右侧固定面板（默认宽度 `440px`，支持拖拽缩放），不遮挡左侧主业务表，顶部提供「历史会话下拉」「当前会话执行模式切换（只读 / 审核 / 完全权限）」「全屏」「收起」按钮。
  3. **全屏（`fullscreen`）**：覆盖主内容区，左侧展示历史会话列表、右侧为宽幅对话与 YAML Diff 展示区，可一键切回侧边栏或收起到气泡。

### 8.2 对话内联审批卡片（无独立弹窗与审核页）

- **统一在 AI 对话流内呈现**：触发 `approval_required` 后，直接在对应 AI 回复消息流中内联渲染**审批确认卡片**，展示风险标签（常规写 / 高危）、目标集群与命名空间、操作摘要、结构化参数（Apply YAML 附带折叠 Diff 预览）、倒计时与「批准执行 / 驳回」按钮；决策完成后卡片原地切换为“已批准并执行 / 已驳回 / 已过期”状态。
- **收起态温和提醒**：若触发审批时用户已将面板收起为悬浮气泡，**不弹独立模态框打断当前操作**，而是点亮悬浮气泡红点角标并弹出轻量 Toast 提示（带「去查看」按钮，点击即展开 AI 对话窗口并滚动定位到该审批卡片）。

### 8.3 系统配置页面（`/settings` — 模型配置与安全策略）

在左侧导航 `governance` 分组下新增一个统一的 **系统配置** 入口（`/settings`，路由守卫 `ai.config.write`，后续平台级系统设置也可统一收敛在此页），包含两个核心 Tab：
- **模型配置（Models）**：
  - 列表展示已配置的 OpenAI 兼容模型（名称、Base URL、Model Name、默认标记、启停状态，API Key 严格脱敏）；
  - 支持新增/编辑/删除、设为默认模型、以及「测试连通性」按钮（实时发起一次轻量 Chat Completion 校验）；
  - 若尚未配置可用模型，AI 助手输入框展示引导提示（管理员可一键跳转 `/settings`）。
- **AI 安全策略（Execution Policy）**：
  - 配置平台默认执行模式、允许的最高执行模式上限、`prod` 环境集群最高模式封顶、高危操作是否始终需审核、单次 Run 最大步数与最大写操作次数熔断阈值、审批单超时时间。

### 8.4 审计日志页 AI 徽章（现有页面增强）

在 [Audits.tsx](file:///Users/linchangkun/workspace/linck/go/aero-kube/web/src/pages/rbac/Audits.tsx) 中：
- 筛选栏新增「执行来源」选择器（全部 / 人工操作 / AI 执行）；
- 表格操作人列中，对 `execution_source === 'ai'` 的记录附加 `<AiSourceBadge />`（Sparkles 图标 + `AI` 紧凑徽章），详情弹窗中展示关联的 AI 执行模式、工具名、Session ID 与审批单 ID。

---

## 9. 分阶段实施路线与验收标准

| 阶段 | 核心交付 | 验收标准 |
| :--- | :--- | :--- |
| **Phase 1：底座 + 平台只读 MCP + 系统配置页 + AI 审计徽章** | 1. 主库迁移：`execution_source` 字段 + `ai.use` / `ai.config.write` 权限码<br>2. 主控制面：`middleware.AISignature` + `/api/v1/mcp` 只读工具集<br>3. `ai-agent/` 独立模块初始化 + `aero_kube_ai` 独立库迁移 + 裁剪版 ADK-Go + OpenAI 协议适配 + 后台 Run/SSE<br>4. 前端：悬浮气泡/侧边栏/全屏 + **系统配置页（模型配置 + 策略）** + 审计页 AI 徽章 | - `make test`、`make ai-test`、`make web-verify` 全通过<br>- 无权限用户通过 MCP 不可见也不可调用无权资源<br>- AI 排障收起气泡/刷新页面后后台继续执行并可无缝续传<br>- 伪造 AI Header 被控制面拒绝 |
| **Phase 2：写操作 MCP + 三档护栏 + 对话内联审批闭环** | 1. 主控制面 MCP 补充写/高危运维工具与 `ToolAnnotations`<br>2. `ai-agent` 落地 `BeforeToolCallback` 三档策略 + `ai_approvals` 状态机 + Apply YAML 预检 Diff<br>3. 前端：AI 对话流内联审批卡片 + 收起态气泡红点与 Toast 引导 | - `read_only` 严格拦截一切写工具<br>- `approval` 暂停并在对话内展示审批卡片，批准后以审批人最新 Token 执行，审计日志记录真实操作人 + AI 徽章<br>- `prod` 集群受 `prod_max_mode` 强制封顶 |
| **Phase 3：自主运维闭环增强** | 1. 变更后自动验证（检查 Pod Ready 与最新 Events）<br>2. 页面上下文自动感知（当前集群/Namespace 胶囊）<br>3. Docker Compose / 生产 Helm 独立服务部署配置 | - 可端到端自主完成“发现异常 → 诊断定位 → 审批执行修复 → 自动验证恢复”完整闭环 |
