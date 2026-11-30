# AeroKube Web Console

`AeroKube` 前端控制台，基于最新 `react-template` 与 `go-template` RBAC 管理前端构建。

## 开发与验证

```bash
pnpm install
pnpm dev       # 默认代理 /api -> http://127.0.0.1:8080
pnpm lint
pnpm test
pnpm build
```

## 会话与存储键

- `aero-kube.access-token`：存储服务端会话令牌（Bearer Opaque Token）。
- `aero-kube-ui`：仅持久化主题与配色偏好，不缓存角色与权限；用户身份与有效权限始终通过 `/api/v1/auth/me` 实时拉取校验。
