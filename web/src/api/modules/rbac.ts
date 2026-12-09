import { apiClient, SKIP_ERR } from '@/api/client';

export type RBACUser = {
  id: string; username: string; display_name: string; enabled: boolean;
  must_change_password: boolean; version: number; created_at: string; updated_at: string;
};
export type Entry = {
  id: string; code: string; name: string; description: string;
  enabled: boolean; builtin: boolean; version: number; created_at: string; updated_at: string;
};
export type Identity = { user: RBACUser; roles: Entry[]; permissions: string[] };
export type Page<T> = { items: T[]; total: number; page: number; page_size: number };
export type Session = { id: string; current: boolean; created_at: string; expires_at: string };
export type LoginState = { failures: number; locked_until: string | null };
export type Audit = {
  id: number; actor_id: string | null; action: string; target_id: string;
  execution_source?: 'human' | 'ai' | 'mcp'; request_id: string; created_at: string; details: unknown;
};
export type RoleClusterScopeAccessLevel = 'read' | 'write';
export type RoleClusterScopeRuleInput = { cluster_id: string; namespace: string; access_level: RoleClusterScopeAccessLevel };
export type RoleClusterScope = RoleClusterScopeRuleInput & {
  id: string; role_id: string; cluster_code?: string; cluster_name?: string; created_at: string; updated_at: string;
};
export type Kind = 'users' | 'roles' | 'permissions';
export type Resource = RBACUser | Entry;
export type Query = Record<string, string | number | boolean | undefined>;

const bindPath = (kind: 'users' | 'roles', id: string) => `/rbac/${kind}/${id}/${kind === 'users' ? 'roles' : 'permissions'}`;

export const rbac = {
  me: () => apiClient.get<Identity>('/auth/me', SKIP_ERR),
  list: <T extends Resource>(kind: Kind, params: Query, signal?: AbortSignal) =>
    apiClient.get<Page<T>>(`/rbac/${kind}`, { ...SKIP_ERR, params, signal }),
  get: <T extends Resource>(kind: Kind, id: string) => apiClient.get<T>(`/rbac/${kind}/${id}`, SKIP_ERR),
  create: (kind: Kind, input: Record<string, unknown>) => apiClient.post<Resource>(`/rbac/${kind}`, input, SKIP_ERR),
  patch: (kind: Kind, id: string, input: Record<string, unknown>) => apiClient.patch<Resource>(`/rbac/${kind}/${id}`, input, SKIP_ERR),
  remove: (kind: Kind, item: Resource) => apiClient.delete(`/rbac/${kind}/${item.id}`, { ...SKIP_ERR, data: { version: item.version } }),
  bindings: (kind: 'users' | 'roles', id: string) => apiClient.get<Entry[]>(bindPath(kind, id), SKIP_ERR),
  bind: (kind: 'users' | 'roles', item: Resource, ids: string[]) => apiClient.put(bindPath(kind, item.id), { ids, version: item.version }, SKIP_ERR),
  userPermissions: (id: string) => apiClient.get<string[]>(`/rbac/users/${id}/permissions`, SKIP_ERR),
  roleUsers: (id: string, params: Query) => apiClient.get<Page<RBACUser>>(`/rbac/roles/${id}/users`, { ...SKIP_ERR, params }),
  changeRoleMembers: (role: Entry, users: RBACUser[], add: boolean) => {
    const data = { version: role.version, user_ids: users.map((u) => u.id), user_versions: Object.fromEntries(users.map((u) => [u.id, u.version])) };
    return add ? apiClient.post(`/rbac/roles/${role.id}/users`, data, SKIP_ERR) : apiClient.delete(`/rbac/roles/${role.id}/users`, { ...SKIP_ERR, data });
  },
  loginState: (id: string) => apiClient.get<LoginState>(`/rbac/users/${id}/login-state`, SKIP_ERR),
  unlock: (user: RBACUser) => apiClient.post(`/rbac/users/${user.id}/unlock`, { version: user.version }, SKIP_ERR),
  resetPassword: (user: RBACUser, password: string, required: boolean) =>
    apiClient.put(`/rbac/users/${user.id}/password`, { new_password: password, version: user.version, must_change_password: required }, SKIP_ERR),
  sessions: (id?: string) => apiClient.get<Session[]>(id ? `/rbac/users/${id}/sessions` : '/auth/sessions', SKIP_ERR),
  revokeUserSessions: (user: RBACUser) => apiClient.delete(`/rbac/users/${user.id}/sessions`, { ...SKIP_ERR, data: { version: user.version } }),
  revokeOwnSession: (id?: string) => apiClient.delete(id ? `/auth/sessions/${id}` : '/auth/sessions', SKIP_ERR),
  profile: (version: number, display_name: string) => apiClient.patch<RBACUser>('/auth/profile', { version, display_name }, SKIP_ERR),
  password: (version: number, current_password: string, new_password: string) =>
    apiClient.put('/auth/password', { version, current_password, new_password }, SKIP_ERR),
  audits: (params: Query, signal?: AbortSignal) => apiClient.get<Page<Audit>>('/rbac/audit-logs', { ...SKIP_ERR, params, signal }),
  roleClusterScopes: (roleId: string) =>
    apiClient.get<{ items: RoleClusterScope[] }>(`/rbac/roles/${encodeURIComponent(roleId)}/cluster-scopes`, SKIP_ERR),
  replaceRoleClusterScopes: (roleId: string, items: RoleClusterScopeRuleInput[]) =>
    apiClient.put<{ items: RoleClusterScope[] }>(`/rbac/roles/${encodeURIComponent(roleId)}/cluster-scopes`, { items }, SKIP_ERR),
};

export function can(identity: Identity | null, permission?: string): boolean {
  if (!identity || identity.user.must_change_password) return false;
  return !permission || identity.roles.some((r) => r.code === 'superadmin' && r.enabled) || identity.permissions.includes(permission);
}
