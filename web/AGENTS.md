# Frontend 开发约定

本目录从 react-template 复制并适配，作为 Go Template 的真实 RBAC 前端。

- 修改任何业务页面之前必须阅读并遵守 [UI_SPEC.md](UI_SPEC.md)。它是全站布局、组件复用、加载边界及验收的统一规则；不得按页面各自发挥。新增规则先写入规范和共享组件，再应用到同类页面。
- 已登录后的路由懒加载和接口加载必须限制在主内容区或对应面板内，不能卸载侧栏/顶栏或触发全局加载；全局加载仅用于首次启动身份验证等应用级状态。

- 仅使用 pnpm；执行 `pnpm lint`、`pnpm test`、`pnpm build` 验证。
- 复用现有 React、Radix/Tailwind 组件、Zustand 和 i18next，不引入模拟登录或展示性业务数据。
- API 通过 `src/api/client.ts`，类型与 RBAC 调用位于 `src/api/modules/rbac.ts`。
- 不透明 token 存取统一使用 `src/auth/session.ts`。权限状态位于 auth slice，刷新后必须从 `/auth/me` 恢复，不把身份与权限持久化。
- 业务路由集中在 `src/lib/routes.tsx`，侧栏与命令搜索复用权限过滤；按钮控制不代替后端授权。
- 新增文案同步维护 en 与 zh-CN。通用 UI 保持模板原有风格。
- 默认 hash 路由；生产由 Caddy 同源转发 `/api/*`，不要恢复原模板 GitHub Pages 部署。
- 不提交 node_modules、dist、截图、临时测试凭证和 `.env`。
