# RBAC 接口与运维

本模块实现传统 RBAC0：用户与角色多对多，角色与权限多对多，多角色权限取并集。没有角色继承、租户隔离、组织数据范围或资源所有权判断。业务权限不自动包含资源所有权限制。新增业务必须明确接入权限中间件；仅创建权限记录不会自动保护路由。

## 1. 初始化与登录

数据库迁移 `000008_create_rbac` 创建用户、角色、权限、关联、会话、登录失败计数及审计表，内置 `superadmin` 角色和七项 RBAC 接口权限。`000009_harden_rbac_lifecycle` 增加首次改密状态、可管理的会话 ID、审计详情和查询索引。版本 10 清理旧演示数据，升级前参见《示例移除与升级》。不创建默认用户或默认密码，也没有公开注册/初始化 HTTP 接口。

在准备好项目配置及 PostgreSQL/PGMQ 依赖后，使用**一次性本地命令**创建管理员。命令会先执行项目迁移，必须使用与服务相同的配置和数据库：

```bash
read -r -s APP_BOOTSTRAP_PASSWORD
export APP_BOOTSTRAP_PASSWORD
go run ./cmd/server bootstrap-admin -c config.yaml -username admin
unset APP_BOOTSTRAP_PASSWORD
go run ./cmd/server start -c config.yaml
```

密码至少 12 个字符且不超过 72 字节。不要把真实密码放入命令行参数、版本库或 HTTP 示例文件。用户表存在任何记录（包含已删除用户）后，初始化命令拒绝再次执行；并发初始化只允许一次成功。

`http/rbac.http` 提供可顺序执行的请求。IDE HTTP Client 的 username/password/newPassword 等本地变量可存入 `http/http-client.private.env.json`（已加入 Git 忽略），不要改动可提交文件来填写真实凭证。

```http
POST /api/v1/auth/login
Content-Type: application/json

{"username":"admin","password":"<初始化时设置的密码>"}
```

成功返回 `access_token`、`token_type: "Bearer"`、`expires_at`、`must_change_password`。后续请求使用 `Authorization: Bearer <access_token>`。这是服务端有状态随机会话，**不是 JWT**，无刷新令牌、自动续期或 Cookie 登录。多实例共享数据库，无需共享签名密钥。服务器重启不会注销尚未到期的会话。

会话默认有效 12 小时，每用户最多 10 个有效会话；超出上限的新登录会淘汰最旧会话。可通过 `auth.session_ttl`（5 分钟至 30 天）、`auth.max_sessions`（1–100）或 `APP_AUTH_SESSION_TTL` / `APP_AUTH_MAX_SESSIONS` 配置，零值使用默认值。期限从数据库实际创建会话时计算，不从等待锁之前计算；配置变更仅影响之后的登录，不主动裁剪现有会话。

当 `must_change_password=true` 时，前端必须先进入改密流程：仅可访问自己的身份、改密、退出和会话管理接口，业务与管理接口返回 `403 PASSWORD_CHANGE_REQUIRED`。使用初始密码调用 `/auth/password` 后重新登录。CLI 初始化管理员使用操作者自己选择的密码，不强制再次修改。

## 2. 接口总表

所有路径以 `/api/v1` 为前缀。除登录外均需有效 Bearer 会话；健康探针和现有 `/metrics` 不受 RBAC 保护，部署层应限制指标端点访问。

| 方法 | 路径 | 额外权限 | 用途 |
| --- | --- | --- | --- |
| POST | `/auth/login` | 无 | 密码登录 |
| POST | `/auth/logout` | 无 | 注销当前会话 |
| GET | `/auth/me` | 无 | 自己的用户信息、角色、有效权限 |
| PUT | `/auth/password` | 无 | 校验旧密码后修改自己的密码 |
| PATCH | `/auth/profile` | 无 | 修改自己的显示名，需已完成强制改密 |
| GET | `/auth/sessions` | 无 | 自己的有效会话及 current 标记 |
| DELETE | `/auth/sessions` | 无 | 注销自己的所有会话，包括当前会话 |
| DELETE | `/auth/sessions/:session_id` | 无 | 注销自己的单个会话，其他人的会话返回404 |
| GET | `/rbac/users` | `rbac.users.read` | 分页查询用户 |
| POST | `/rbac/users` | `rbac.users.write` | 创建用户，可同事务提交 role_ids |
| GET | `/rbac/users/:id` | `rbac.users.read` | 用户详情 |
| PUT | `/rbac/users/:id` | `rbac.users.write` | 更新资料、启停用户 |
| PATCH | `/rbac/users/:id` | `rbac.users.write` | 更新提供的 display_name / enabled / role_ids |
| DELETE | `/rbac/users/:id` | `rbac.users.write` | 软删除用户 |
| PUT | `/rbac/users/:id/password` | `rbac.users.write` | 管理员重置密码 |
| DELETE | `/rbac/users/:id/sessions` | `rbac.users.write` | 撤销用户全部会话 |
| GET | `/rbac/users/:id/sessions` | `rbac.users.read` | 查看用户有效会话，不含令牌或摘要 |
| GET | `/rbac/users/:id/login-state` | `rbac.users.read` | 登录失败次数和 locked_until |
| POST | `/rbac/users/:id/unlock` | `rbac.users.write` | 清除账号登录失败窗口，不会启用停用账号 |
| GET | `/rbac/users/:id/roles` | `rbac.users.read` | 已分配角色，包含停用角色 |
| PUT | `/rbac/users/:id/roles` | `rbac.users.write` | 原子替换用户角色 |
| GET | `/rbac/users/:id/permissions` | `rbac.users.read` | 用户当前有效权限编码 |
| GET / POST | `/rbac/roles` | `rbac.roles.read` / `rbac.roles.write` | 分页查询 / 创建角色 |
| GET / PUT / DELETE | `/rbac/roles/:id` | `rbac.roles.read` / `rbac.roles.write` | 详情 / 更新 / 删除角色 |
| PATCH | `/rbac/roles/:id` | `rbac.roles.write` | 更新提供的名称、描述、状态或 permission_ids |
| GET | `/rbac/roles/:id/users` | `rbac.roles.read` 且 `rbac.users.read` | 分页查询成员，assigned=false 查询未分配用户 |
| POST / DELETE | `/rbac/roles/:id/users` | `rbac.roles.read` 且 `rbac.users.write` | 批量添加 / 取消该角色的用户关联 |
| GET | `/rbac/roles/:id/permissions` | `rbac.roles.read` | 已分配权限，包含停用权限 |
| PUT | `/rbac/roles/:id/permissions` | `rbac.roles.write` | 原子替换角色权限 |
| GET / POST | `/rbac/permissions` | `rbac.permissions.read` / `rbac.permissions.write` | 分页查询 / 创建权限 |
| GET / PUT / DELETE | `/rbac/permissions/:id` | `rbac.permissions.read` / `rbac.permissions.write` | 详情 / 更新 / 删除权限 |
| PATCH | `/rbac/permissions/:id` | `rbac.permissions.write` | 只更新提供的名称、描述或状态 |
| GET | `/rbac/audit-logs` | `rbac.audit.read` | 分页查询成功操作审计 |


## 3. 数据契约

### 通用约定

- 返回格式沿用项目约定：成功 HTTP 200，直接返回资源、分页或操作结果；错误 `{ "code": "...", "message": "...", "request_id": "..." }`。
- `id` 为 UUID；时间为 RFC3339；用户、角色、权限初始 `version=1`。
- 对资源更新、删除、密码修改、关联替换、管理员会话撤销及账号解锁需提交资源当前 `version`。过期版本返回 409，不会覆盖别人修改。关联替换使父资源 `version+1`；会话撤销和解锁不改变用户版本。自己的会话删除不需版本：依靠会话所属用户和不可猜测的会话 ID 限定操作。
- PUT 用户/角色/权限不是 PATCH，`enabled` 必填。用户 `display_name`、角色/权限 `description` 未提供时置空；角色/权限 `name` 必填。
- PATCH 只修改明确提供的字段，至少提供一个可修改字段和 `version`，不会因为只发送 `enabled` 而清空显示名或描述。显式空字符串可以清空可选资料；`null` 不等同于省略，会被拒绝。
- JSON 请求上限 64 KiB，拒绝未知字段、错误大小写字段、重复字段、非法 UTF-8、非对象和多个拼接 JSON。文本字段中的 NUL 返回400，不会让数据库错误泄漏成500。密码和会话摘要不会返回给客户端。

### 分页

`GET /rbac/users?page=1&page_size=20&search=alice&enabled=true`

- `page` 默认 1，最大 1,000,000；`page_size` 默认 20，范围 1–100。
- `search` 最长 128 字节，按用户名/显示名或编码/名称进行字面量子串匹配（不是 SQL 通配符，忽略大小写）。
- `enabled` 可选，`true` / `false` 过滤资源状态。
- 用户列表支持 `role_id=<UUID>`；停用角色的成员也会列出，因为这是关联查询而非有效权限查询。
- 审计 `search` 匹配 action 或 target_id（区分大小写）；支持 `actor_id`、`action`、`target_id` 精确匹配以及 RFC3339 `from`（含）/ `to`（不含）时间过滤；不使用 `enabled`。同时提供 from/to 时需 from 早于 to。
- 结果 `{ "items": [], "total": 0, "page": 1, "page_size": 20 }`。列表与计数为独立查询，并发变更时允许短暂差异；资源列表按创建时间和 ID 倒序，审计按 ID 倒序。

### 用户

创建：

```json
{"username":"alice","display_name":"Alice","password":"<12字符以上的密码>","enabled":true}
```

用户名创建时去除首尾空格并转小写，3–64 位 `[a-z0-9_.-]`，首位为字母或数字，创建后不可更改。用户名即使软删除也不复用。显示名最长 128 字符。创建时 `enabled` 省略默认为 true；未提供 `role_ids` 时不赋予角色。

新用户默认 `must_change_password=true`。确实不适合交互式初始改密的受控账号，可在创建时明确传 `"must_change_password":false`。该字段不是普通 PUT/PATCH 用户接口的可编辑字段，不能用更新资料绕过改密要求。

更新：

```json
{"display_name":"Alice Chen","enabled":true,"version":1}
```

删除 / 撤销会话：`{"version":1}`。

部分更新：`PATCH /rbac/users/:id` 携带 `{"enabled":false,"version":1}`，原显示名保持不变。自主资料更新：`PATCH /auth/profile` 携带 `{"display_name":"Alice Chen","version":1}`，不允许提供 enabled、角色或权限。

账号解锁：`POST /rbac/users/:id/unlock` 携带 `{"version":1}`。登录状态示例 `{"failures":5,"locked_until":"2026-09-25T09:15:00Z"}`；窗口过期后返回 failures=0、locked_until=null。解锁受目标用户权限范围保护，不能凭低权限管理角色解锁超级管理员。

自己改密：

```json
{"current_password":"<旧密码>","new_password":"<新密码>","version":1}
```

管理员重置：`{"new_password":"<新密码>","version":1}`，默认要求下次登录先修改密码；有明确业务理由时可额外指定 `"must_change_password":false`。自主改密不能指定此字段，成功后自动解除改密要求。新密码不能与当前密码相同。两种操作都清除旧登录失败窗口并撤销该用户所有旧会话，包括自己改密使用的当前会话，客户端需要重新登录。

### 角色与权限

创建：

```json
{"code":"permission_reader","name":"权限目录只读","description":"只允许查看权限目录","enabled":true}
```

`code` 为 2–64 位小写标识，首位为字母，剩余可含数字、下划线、点、冒号、连字符，创建后不可更改。`name` 最长 128 字符，`description` 最长 1024 字符。更新请求省略 code，并增加 version；删除请求为 `{"version":1}`。

### 关联替换

用户 POST/PUT/PATCH 可携带 `role_ids: ["<角色UUID>"]`；角色 POST/PUT/PATCH 可携带 `permission_ids: ["<权限UUID>"]`。资料和完整关联集合在同一事务保存，任一关联不存在、越权或版本冲突时全部回滚，不留下半成品用户或角色。省略关联字段保留原关联，显式 `[]` 清空，`null` 非法；权限目录接口不接受 `permission_ids`。最大关联数量与下述独立替换接口一致。组合保存可能同时递增资料和关联版本，客户端必须使用返回资源的实际 version，不能推算 `+1`。

### 批量分配角色成员

`GET /rbac/roles/:id/users?assigned=true` 查询已分配用户，默认 true；`assigned=false` 查询未分配用户。支持通用 search、enabled、page、page_size。用户列表携带 role_id 时也支持 assigned，未指定 role_id 时忽略 assigned。

POST 添加、DELETE 取消关联，body 格式相同：

```json
{"version":3,"user_ids":["<用户UUID>"],"user_versions":{"<用户UUID>":5}}
```

`version` 是角色当前版本；每个用户都必须提交当前版本；一次1至100个用户。只变更这一角色的成员关系，保留各用户的其他角色。先验证整批版本、当前关联和委派范围，再批量写入；任一项失败整体回滚。重复添加或取消不存在的关联返回 `409 MEMBERSHIP_CHANGED`，过期版本返回 `409 VERSION_CONFLICT`。成功返回 `{"updated":true}`，角色和所选用户版本递增，前端须重新查询。最后管理员保护适用；每个用户的变更均有 before/after 审计，另有 roles.members.add/remove 事件。

### 独立全量替换

```json
{"ids":["<角色或权限 UUID>"],"version":1}
```

`ids` 必填且 UUID 不重复；用户最多关联 100 个角色，角色最多关联 1000 项权限。`[]` 表示清空，`null` 非法。替换是全量操作，不是追加，查询和写入采用批量 SQL。返回 `{"updated":true,"version":2}`。任何无效关联、越权或版本冲突都会整体回滚，原关联保留。

### 错误码

| 状态 | code | 含义 |
| --- | --- | --- |
| 400 | `INVALID_ARGUMENT` | 参数、UUID、分页、密码策略、JSON 或 version 非法 |
| 401 | `UNAUTHORIZED` | 凭证缺失、过期、被撤销、账号停用或密码错误 |
| 403 | `FORBIDDEN` | 无接口权限或试图委派超出自身权限的角色/权限 |
| 403 | `PASSWORD_CHANGE_REQUIRED` | 需要先修改初始或管理员重置密码 |
| 404 | `NOT_FOUND` | 资源不存在或用户已删除 |
| 409 | `VERSION_CONFLICT` | 版本过期 |
| 409 | `MEMBERSHIP_CHANGED` | 批量分配的关联状态已变化 |
| 409 | `CONFLICT` | 重复名称、资源仍被引用、重复初始化 |
| 409 | `LAST_ADMIN` | 操作将导致没有启用的超级管理员 |
| 409 | `BUILTIN_RESOURCE` | 修改/删除内置角色、权限或替换内置角色权限 |
| 429 | `LOGIN_THROTTLED` | 同用户名 15 分钟窗口内已失败 5 次 |
| 500 | `INTERNAL` | 数据库或其他内部异常，不返回底层技术信息 |

## 4. 授权与安全规则

1. 每次认证、鉴权都查数据库；角色/权限停用、取消关联对后续请求即时生效。不将客户端 `X-User-ID`、`X-User-Role` 或令牌内声明当作权限来源。已经通过检查的在途业务请求不强行取消。
2. 用户停用/删除、密码修改/重置会撤销全部会话；重新启用用户不会复活旧会话。角色撤权不强制注销，但后续操作会被拒绝。
3. 启用的 `superadmin` 是显式超级管理员角色，可操作所有权限，包括后续新建权限。`/auth/me` 列出当前启用的权限编码，不返回 `*`。内置角色与权限不可修改、删除；绑定 `superadmin` 仅超级管理员可执行。
4. RBAC 管理变更在事务内用 PostgreSQL advisory lock 串行化，再次验证当前会话有效性和权限、检查版本、执行变更、检查“至少一位启用超级管理员”，并写入审计。同实例/多实例并发撤销最后管理员都受保护。等待锁期间过期或已被撤销的会话不能继续写入。全部会话撤销与登录建会话使用同一用户行锁，保证已进入建会话阶段的登录不会漏出撤销范围；撤销之后的新登录仍然允许。此全局写锁适合管理面，不建议将其用于高吞吐业务写入。密码哈希与比较在全局管理写锁之外执行，提交时重新核对会话、版本和密码是否变更。
5. 管理员不能授予自己没有的权限。非超级管理员操作用户或角色时，原有角色涉及的权限也必须在自身权限范围内，不能通过替换绑定、重置高权限用户密码或启用高权限角色间接提权。停用权限也不会绕过该检查；需要超级管理员恢复超出自身权限范围的资源。持有 `rbac.permissions.write` 可以创建自定义权限、编辑其名称/描述或删除未被引用的权限；改变权限启停状态仍受授权范围约束，避免目录维护者通过重新启用已撤销权限提权。
6. 角色仍被用户引用、权限仍被角色引用时禁止删除，先解除关联。删除用户保留用户行和历史审计，移除角色关联与会话。
7. 密码使用 bcrypt cost 12；随机会话使用 32 字节随机数，只保存 SHA-256 摘要。会话管理返回独立 UUID，不返回令牌摘要。不记录请求密码和完整令牌。成功登录、注销及管理变更记录 actor/action/target/request_id；用户/角色/权限变更的 details 包含 before/after，绑定变更可还原原关联及新关联。密码操作只记录改密要求及撤销标记，不记录密码或哈希。失败登录保存在短期限流计数中，拒绝请求由现有请求日志记录，审计接口不是全部安全事件流水。
8. 登录错误对不存在账号、停用账号和错误密码使用相同返回。账户限流保存在 PostgreSQL，跨进程共享；还应在入口代理配置 IP 限流，避免攻击者轮换用户名消耗 bcrypt 计算资源。

### 审计可读性与兼容

审计可读性：新写入的 `details.actor_snapshot` 和 `details.target_snapshot` 保存操作时的 ID、用户名/编码、显示名称/名称，与业务操作处于同一事务。更新、删除以变更前名称标识对象；创建从变更后快照取得对象 UUID。批量角色成员操作在 `details.operation.members` 保存本次涉及的公开用户信息。既有 `before` / `after` 保持兼容；无需数据库迁移，不回填或篡改历史日志。

审计 `search` 支持不区分大小写的动作、目标标识及快照内容匹配（包括人名、用户名、角色/权限名称与编码），按字面子串匹配；该 JSON 搜索适合当前管理规模，大量历史数据应配合时间与动作筛选并按实际查询计划建设索引或归档。界面仅提供名称搜索、操作选择与时间范围，不提供 UUID 输入条件；后端精确 ID 参数保留供 API 集成使用。详情展示字段前后值、关联增减及会话撤销等结果；历史无名称快照时显示“未记录名称”，不使用当前目录值伪造历史名称。审计只授予 `rbac.audit.read` 即可读取这些快照，无需额外的用户、角色目录读取权限。

## 5. 新业务接入

在数据库迁移或权限管理接口创建 `orders.read` 等权限，再把权限绑定到角色、把角色绑定到用户。路由需显式安装认证及权限中间件：

```go
orders := api.Group("/orders", middleware.RBACAuth(rbacService))
orders.GET("", middleware.RBACPermission(rbacService, "orders.read"), orderHandler.List)
orders.POST("", middleware.RBACPermission(rbacService, "orders.write"), orderHandler.Create)
```

Handler 继续从 `model.UserFromContext(ctx)` 获取真实用户 ID。业务模块可沿用该上下文记录操作人。

RBAC 仓储使用参数化 pgx SQL，表名只从固定白名单选择，复杂授权/事务 SQL 位于 `internal/repository/rbac_repository.go`，并非 sqlc 生成文件。RBAC 迁移暂不加入 sqlc schema 输入，避免生成未使用的重复模型；公共基础设施继续使用 sqlc。

## 6. 验证与部署边界

```bash
go test -race ./...
make lint
make test-integration-rbac DATABASE_DSN='postgres://.../testdb?sslmode=disable'
```

RBAC 集成测试连接**真实 PostgreSQL**，使用独立随机 schema、真实应用 Router 和 HTTP 测试服务器；测试后只删除自己的 schema。需要 CREATE SCHEMA 权限及 pgcrypto 可用。该测试不需要 PGMQ 或 RabbitMQ，完整服务启动仍遵循项目原有依赖。测试覆盖业务请求、会话失效、越权、最后管理员保护、并发、事务回滚及审计，未配置 DSN 时默认构建标签测试不会假装执行数据库验收。

生产部署必须使用 HTTPS、受限数据库账号和安全配置分发，隔离健康/指标网络。没有 MFA、邮件找回密码、SSO 或租户数据权限。账号限流窗口自动到期，授权管理员也可以显式解锁。所有管理员忘记密码或无法登录时，应由有数据库运维权限的人员按受审计流程恢复，不提供公开后门。

登录时按过期时间索引分批清理过期会话及一小时前的登录失败窗口，每次最多100条；低流量系统可以另加定时清理。审计记录默认长期保留，请依据实际留存要求制定归档策略。已使用上一版 RBAC 的数据库需要执行新增 `000009`，原有用户不会被自动强制改密，现有会话会补齐 UUID。回滚时先回滚 `000009`，再回滚 `000008`；回滚 `000008` 会删除全部 RBAC 数据，应先停服务并备份，并配套回滚应用代码。

`000009` 包含表结构变更、现有会话 UUID 回填和索引创建，不承诺无锁在线迁移；数据量较大时先在副本评估耗时，并安排维护窗口。
