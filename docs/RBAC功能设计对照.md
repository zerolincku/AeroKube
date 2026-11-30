# RBAC 功能设计对照

2026-09-26 根据实际试用反馈重新设计管理流程。之前将资料编辑、绑定和成员管理拆成连续弹窗，接口虽可调用，但操作不连贯。本轮以成熟开源项目的实际源码作为功能逻辑参照，在现有 Go/React 技术栈实现。

## 参照来源

### 国际项目页面结构（2026-09-26 第二轮）

本轮重新组织真实前端，主要参照 [Keycloak 管理指南](https://www.keycloak.org/docs/latest/server_admin/) 的用户详情和角色映射界面，并实际查看其官方角色映射截图。补充参考 [authentik 用户管理](https://docs.goauthentik.io/users-sources/user/user_basic_operations/) 的 Overview/Roles/Sessions 分区，以及 [Grafana 服务端用户管理](https://grafana.com/docs/grafana/latest/administration/user-management/server-user-management/) 的账号与权限操作路径。

- 用户、角色、权限新建与详情改为可直接访问的独立页面；用户/角色编辑按基本信息、授权、账号安全分标签。
- 名称是详情入口；列表保留编辑与授权快捷操作，启停、删除等低频操作放入更多菜单。
- 授权使用搜索、分组行、复选框和已选标签，避免弹窗内嵌多层滚动；主内容区滚动，保存栏保持可达。
- 标签切换保留未提交表单；资料和授权仍走原来的原子保存接口，不照搬外部项目的数据模型。
- 只读与内置资源保留查看入口和保护说明。成员管理继续使用独立列表，危险操作保留确认。

这是页面结构和交互逻辑借鉴，没有复制这些项目的代码、商标或配色，也不声称具备它们的身份提供商、组织、SSO 等能力。

### 原有功能流程参考

参考 [RuoYi-Vue](https://github.com/yangzongzhuan/RuoYi-Vue) 与其官方 [Vue3 前端](https://github.com/yangzongzhuan/RuoYi-Vue3)。二者为 MIT 开源项目；本轮借鉴管理流程，没有复制其 Java/Vue 代码，也没有把整套系统嵌入本项目。

查阅时固定版本：后端 `13db1fcef36bee9ce45d2d636a1d4e8f5ed5bbc3`，Vue3 前端 `838965c5a18d2c61b73ec30c6e288057aaa08b63`。

| 实际源码 | 采用的功能逻辑 | 本项目实现 |
| --- | --- | --- |
| [用户管理](https://github.com/yangzongzhuan/RuoYi-Vue3/blob/838965c5a18d2c61b73ec30c6e288057aaa08b63/src/views/system/user/index.vue) | 新增/编辑表单包含 roleIds；资料与角色一起保存 | AccountRoleEditor + 用户 POST/PATCH role_ids，同事务处理 |
| [角色管理](https://github.com/yangzongzhuan/RuoYi-Vue3/blob/838965c5a18d2c61b73ec30c6e288057aaa08b63/src/views/system/role/index.vue) | 编辑角色同时选择权限树，支持展开和全选 | AccountRoleEditor + BindingSelector；提交 permission_ids |
| [分配用户](https://github.com/yangzongzhuan/RuoYi-Vue3/blob/838965c5a18d2c61b73ec30c6e288057aaa08b63/src/views/system/role/authUser.vue) | 角色拥有独立的成员管理页，支持批量取消授权 | /rbac/roles/:roleId/members，已分配用户分页列表 |
| [选择用户](https://github.com/yangzongzhuan/RuoYi-Vue3/blob/838965c5a18d2c61b73ec30c6e288057aaa08b63/src/views/system/role/selectUser.vue) | 从尚未分配的用户中选择并批量添加 | 同页未分配用户标签，服务端 assigned=false 查询及 POST 增量关联 |
| [用户分配角色](https://github.com/yangzongzhuan/RuoYi-Vue3/blob/838965c5a18d2c61b73ec30c6e288057aaa08b63/src/views/system/user/authRole.vue) | 提供专门的角色分配入口 | 保留分配角色快捷入口，复用统一选择器 |

## 操作闭环

1. 新建角色：填写编码、名称和说明 → 在分组树勾选权限 → 一次保存；绑定失败不留下空角色。
2. 新建用户：填写账户资料和初始密码 → 勾选角色 → 一次保存；重复名、无效角色或越权时整体失败。
3. 编辑：加载最新资料和当前关联后才允许提交；没有目录读取权限时仅编辑资料，省略关联字段，不误清空授权。
4. 批量分配：角色列表/详情 → 分配用户 → 未分配用户 → 搜索/分页/多选 → 确认。取消授权在已分配标签执行，只去掉这一角色。
5. 搜索授权：已选标签保持可见；搜索、展开/折叠和全选只作用于当前匹配项，不丢失隐藏选项；已有停用项可取消，不能新勾选停用项。
6. 并发或失败：版本冲突不静默覆盖；绑定加载失败不允许保存；清空完整关联需额外确认；批量分配逐一检查用户版本并整体回滚。

## 保留的本项目安全语义

- 每次请求读取真实权限，撤权对后续请求生效；不使用前端缓存作为授权依据。
- 使用现有管理事务锁、乐观版本、委派边界和最后管理员保护；批量成员操作也受这些约束。
- 用户最多100个角色，角色最多1000项权限，成员操作每批最多100用户。
- 组合保存与批量操作均写审计；密码、令牌与哈希不进入审计详情。
- 保留真实登录、强制改密、密码重置、登录解锁、会话撤销、启停、引用删除限制和审计过滤。

## 明确的设计取舍

若依权限树基于菜单和按钮，本项目基于后端 permission code，将 `rbac.users.read/write` 等按资源前缀分组；分组节点只是选择辅助，不是权限继承，也不会因选择一个节点自动保护新业务 API。新增权限必须接入后端鉴权。

本轮不引入部门、岗位、数据范围、菜单编辑、租户、字典、代码生成和演示看板。仍是传统 RBAC0，不声称复刻若依全部能力。批量分配采用角色版本和逐用户版本，比无版本覆盖更保守；并发修改后需要刷新。

接口字段与错误码见 [接口与运维](RBAC接口与运维.md)，实际测试与本地部署记录见 [前后端整合验收](前后端整合验收.md)。
