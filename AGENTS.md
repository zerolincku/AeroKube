# AGENTS.md: aero-kube AI 协作入口

本文件只保留全局约束和手册索引。具体开发规范请按修改范围阅读对应手册。

## 全局约束

1. 执行 shell 命令前需要 `source ~/.zshrc`，其中包含项目依赖的环境变量。
2. 可能存在多个线程同时修改本仓库；遇到无关文件变更直接忽略，不要回滚他人修改。
3. 遇到问题时，条件允许的情况下优先使用本地已有工具、日志、测试或代码路径探查根因，不要直接猜测。
4. 后端分层依赖受 `.go-arch-lint.yml` 强制约束，提交前必须通过 `make test`（含 `go-arch-lint check`）。

## 开发手册

- 后端、数据库（SQLite / PostgreSQL）、迁移、RBAC、KubeAgent、缓存/锁、构建发布：见 [后端开发规范与手册](docs/ai/后端开发规范与手册.md)。
- 前端、UI、路由、API 客户端、RBAC 权限状态、i18n：见 [前端开发规范与手册](docs/ai/前端开发规范与手册.md)。
- 模板底层架构参考文档：
  - [RBAC 接口与运维](docs/RBAC接口与运维.md)
  - [快速开发新业务模块指南](docs/快速开发新业务模块指南.md)
  - [架构分层约束](docs/架构分层约束.md)
  - [缓存设计](docs/缓存设计.md)

## 适用规则

- 修改 `cmd/`、`internal/`、`pkg/`、`db/`、`http/`、根配置或后端文档时，必须遵守后端手册。
- 修改 `web/` 时，必须遵守前端手册；如涉及接口契约，也必须同时遵守后端手册。
- 新增或修改 API 时，必须同步后端实现、前端 `web/src/api/modules/*` typed API、相关页面、`README.md` / `README-zh.md` 和 `http/*.http` 示例。
- 新增数据库迁移时，必须使用 `make new-migration name=xxx DRIVER=sqlite|postgres` 确保 `db/migrations/<driver>/` 下 up/down 文件成对、命名连续（双驱动改动需同步维护两套脚本并由 `db/migrations/embed.go` 内嵌）。
