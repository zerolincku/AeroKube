# RBAC 本地验收记录

> 历史验收记录：本文中的测试数量、路由数量及种子权限数量属于移除演示模块之前的版本。当前变更和验证边界见《示例移除与升级》。


本文件保留首轮实现的验收结果；后续复审的最终结果见 [RBAC复审与完善.md](RBAC复审与完善.md)。

日期：2026-09-25。

## 环境与边界

- Go 1.27.1 / macOS arm64；项目 lint、漏洞工具沿用 Makefile 固定版本和 Go 1.27.0 工具链。
- 独立 PostgreSQL 18.1 容器，测试数据库 `rbac_test`，每组测试创建独立随机 schema。
- 使用实际 App.Router、TCP HTTP 测试服务器、真实 pgx SQL 和数据库事务，不使用内存 RBAC/mock repository。
- 测试执行 114 个 HTTP 请求，包含成功路径及预期的 400/401/403/404/409/429 拒绝路径。
- 未修改现有开发数据库，未执行真实部署环境迁移。本次没有启动完整 PGMQ/RabbitMQ 后台服务，不把模块验收表述为生产部署验收。

## 已通过的门禁

`make verify` 返回 0：架构规则、模块校验、`go mod tidy -diff`、integration 构建检查、全项目 `go test -race ./...`、`go vet ./...`、golangci-lint 全部通过（0 issues）。

govulncheck：代码实际可达漏洞为 0、导入包漏洞为 0；依赖模块层仍报告 1 项未被本代码调用的漏洞，未在 RBAC 任务中扩展进行无关依赖升级。

`make build` 返回 0；`git diff --check` 和新增 Go 文件 gofmt 检查通过。

## 真实集成测试

复验命令（DSN 指向可创建测试 schema 的隔离 PostgreSQL）：

```bash
make test-integration-rbac DATABASE_DSN='<隔离测试数据库连接串>'
```

本次执行 `go test -race -tags=integration ./internal/app -run RBAC -count=1 -v`，总计 119.319 秒，五组全部通过：

| 测试 | 证据与覆盖 |
| --- | --- |
| `TestRBACLifecycleIntegration` | 用户/角色创建、登录、权限绑定、历史业务写入与真实操作人校验（该演示模块现已移除）、撤权即时生效、角色/账号停用、注销、撤销全部会话、改密与重置、软删除；持久化 24 条成功操作审计 |
| `TestRBACSafetyIntegration` | 重复初始化、最后管理员、内置资源、重复用户名、非法 UUID/分页/未知字段、版本冲突、向高权限角色提权、重置管理员密码拦截、批量绑定失败整体回滚、引用删除409、权限停用、账户限流及窗口恢复、过期会话、仅存令牌摘要 |
| `TestRBACConcurrentAdminProtectionIntegration` | 两名超级管理员并发停用自己：恰好一次成功、一次失败，数据库最终恰好一名有效超级管理员 |
| `TestRBACGatewayHeaderCannotAuthenticateIntegration` | 伪造用户 ID 和超级管理员请求头仍返回401 |
| `TestRBACMultiRoleAndMigrationIntegration` | 多角色权限去重并集、移除角色后收回写权限、分页过滤、迁移 down/up 重放后恢复九项内置权限 |

实测修正了 PostgreSQL 18 对被引用资源删除返回 `SQLSTATE 23001` 的错误映射：最初误报500，修正后角色和权限引用删除均返回409，并加入仓储错误映射回归测试。

测试后的数据库检查确认 `rbac_test_%` schema 数量为 0；专用测试容器已停止并自动删除，不保留占用端口的服务。
