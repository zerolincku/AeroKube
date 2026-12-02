import type { TFunction } from 'i18next';
import type { Audit } from '@/api/modules/rbac';

export const auditActions = [
  'bootstrap', 'auth.login', 'auth.logout', 'auth.profile.update', 'auth.change_password',
  'auth.sessions.revoke', 'users.create', 'users.update', 'users.delete', 'users.unlock',
  'users.reset_password', 'user.password.reset', 'users.sessions.revoke', 'users.bindings.replace',
  'roles.create', 'roles.update', 'roles.delete', 'roles.bindings.replace',
  'roles.members.add', 'roles.members.remove', 'permissions.create', 'permissions.update',
  'permissions.delete',
  'clusters.create', 'clusters.update', 'clusters.credential.update', 'clusters.delete',
  'clusters.node.cordon', 'clusters.node.drain', 'clusters.node.update', 'clusters.node.ssh',
  'clusters.node.ssh.exec', 'nodes.ssh.file.upload', 'nodes.ssh.file.download',
  'namespaces.create', 'namespaces.update', 'namespaces.quota.update', 'namespaces.delete',
  'workloads.scale', 'workloads.restart', 'workloads.trigger', 'workloads.suspend',
  'workloads.rollback', 'workloads.yaml.apply', 'workloads.delete',
  'pods.delete', 'pods.exec', 'pods.exec.command', 'pods.file.upload', 'pods.file.download',
  'resources.secret.reveal', 'resources.yaml.apply', 'resources.config.update', 'resources.delete',
  'crds.object.apply', 'crds.object.delete', 'rbac.role.scopes.update',
] as const;

export function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown> : {};
}

function entity(value: unknown) {
  const snapshot = record(value);
  return record(snapshot.user || snapshot.resource || value);
}

export function auditName(value: unknown): string {
  const snapshot = entity(value);
  const name = typeof snapshot.display_name === 'string' ? snapshot.display_name : snapshot.name;
  const code = typeof snapshot.username === 'string' ? snapshot.username : snapshot.code;
  return [name, code].filter((part, index, parts) =>
    typeof part === 'string' && part && parts.indexOf(part) === index
  ).join(' · ');
}

export function auditAction(action: string, t: TFunction): string {
  return (auditActions as readonly string[]).includes(action)
    ? t(`rbac.audit.actions.${action.replaceAll('.', '_')}`)
    : t('rbac.audit.unknownAction');
}

function strField(obj: Record<string, unknown>, ...keys: string[]): string {
  for (const key of keys) {
    const v = obj[key];
    if (typeof v === 'string' && v.trim()) return v.trim();
  }
  return '';
}

function k8sTargetLabel(audit: Audit, details: Record<string, unknown>): string {
  const snap = record(details.target_snapshot);
  const cluster = strField(snap, 'cluster', 'cluster_code') || strField(details, 'cluster', 'cluster_code');
  const ns = strField(snap, 'namespace') || strField(details, 'namespace');
  const pod = strField(snap, 'pod', 'pod_name') || strField(details, 'pod', 'pod_name');
  const node = strField(snap, 'node', 'node_name') || strField(details, 'node', 'node_name');
  const host = strField(snap, 'host') || strField(details, 'host');
  const kind = strField(snap, 'kind') || strField(details, 'kind');
  const resName = strField(snap, 'resource', 'resource_name') || strField(details, 'resource', 'resource_name');

  if (pod) {
    return [cluster, ns, pod].filter(Boolean).join('/');
  }
  if (node) {
    const base = [cluster, node].filter(Boolean).join('/');
    return host && host !== node ? `${base} (${host})` : base;
  }
  if (resName) {
    return [cluster, ns, kind, resName].filter(Boolean).join('/');
  }
  // 平台集群/节点/Pod/资源操作会把可读路径（如 clusterCode/ns/podName 或 clusterCode/nodeName）存入 target_id
  if (typeof audit.target_id === 'string' && audit.target_id.includes('/')) {
    return audit.target_id;
  }
  return '';
}

export type AuditTargetParts = {
  primary: string;
  secondary?: string;
  full: string;
};

export function auditActorShort(audit: Audit, t: TFunction): { label: string; title: string } {
  const details = record(audit.details);
  const historicalActor = audit.actor_id && [details.before, details.after].find(
    (snapshot) => entity(snapshot).id === audit.actor_id
  );
  const snap = entity(details.actor_snapshot);
  const hist = entity(historicalActor);
  const username = strField(snap, 'username', 'code') || strField(hist, 'username', 'code');
  const full = auditPeople(audit, t).actor;
  if (username) {
    return { label: username, title: full };
  }
  return { label: full, title: full };
}

export function auditTargetParts(audit: Audit, t: TFunction): AuditTargetParts {
  const details = record(audit.details);
  const snap = record(details.target_snapshot);
  const cluster = strField(snap, 'cluster', 'cluster_code') || strField(details, 'cluster', 'cluster_code');
  const ns = strField(snap, 'namespace') || strField(details, 'namespace');
  const pod = strField(snap, 'pod', 'pod_name') || strField(details, 'pod', 'pod_name');
  const node = strField(snap, 'node', 'node_name') || strField(details, 'node', 'node_name');
  const host = strField(snap, 'host') || strField(details, 'host');
  const kind = strField(snap, 'kind') || strField(details, 'kind');
  const resName = strField(snap, 'resource', 'resource_name') || strField(details, 'resource', 'resource_name');

  if (pod) {
    const scope = [cluster, ns].filter(Boolean).join(' / ');
    return { primary: pod, secondary: scope || undefined, full: [cluster, ns, pod].filter(Boolean).join('/') };
  }
  if (node) {
    const meta = [cluster, host && host !== node ? host : ''].filter(Boolean).join(' · ');
    return { primary: node, secondary: meta || undefined, full: [cluster, node].filter(Boolean).join('/') };
  }
  if (resName) {
    const scope = [cluster, ns, kind].filter(Boolean).join(' / ');
    return { primary: resName, secondary: scope || undefined, full: [cluster, ns, kind, resName].filter(Boolean).join('/') };
  }
  if (typeof audit.target_id === 'string' && audit.target_id.includes('/')) {
    const segments = audit.target_id.split('/').filter(Boolean);
    if (segments.length >= 2) {
      const primary = segments[segments.length - 1];
      const secondary = segments.slice(0, -1).join(' / ');
      return { primary, secondary, full: audit.target_id };
    }
    return { primary: audit.target_id, full: audit.target_id };
  }

  // RBAC 用户/角色/权限对象
  const ent = entity(details.target_snapshot);
  const fallbackEnt = entity(details.before);
  const afterEnt = entity(details.after);
  const code = strField(ent, 'username', 'code') || strField(fallbackEnt, 'username', 'code') || strField(afterEnt, 'username', 'code');
  const displayName = strField(ent, 'display_name', 'name') || strField(fallbackEnt, 'display_name', 'name') || strField(afterEnt, 'display_name', 'name');
  const full = auditPeople(audit, t).target;
  if (code && displayName && code !== displayName) {
    return { primary: code, secondary: displayName, full };
  }
  return { primary: code || displayName || full, full };
}

export function auditPeople(audit: Audit, t: TFunction) {
  const details = record(audit.details);
  const historicalActor = audit.actor_id && [details.before, details.after].find(
    (snapshot) => entity(snapshot).id === audit.actor_id
  );
  const k8sTarget = k8sTargetLabel(audit, details);
  return {
    actor: auditName(details.actor_snapshot) || auditName(historicalActor) ||
      (audit.actor_id ? t('rbac.audit.nameUnavailable') : t('rbac.audit.system')),
    target: k8sTarget || auditName(details.target_snapshot) || auditName(details.before) ||
      auditName(details.after) || t('rbac.audit.nameUnavailable'),
  };
}

export type AuditChange = { field: string; before: string; after: string };

export function auditChanges(audit: Audit, t: TFunction): AuditChange[] {
  const details = record(audit.details);
  const before = entity(details.before);
  const after = entity(details.after);
  const changes: AuditChange[] = [];
  const display = (value: unknown): string => {
    if (typeof value === 'boolean') return t(value ? 'rbac.audit.yes' : 'rbac.audit.no');
    return typeof value === 'string' && value ? value : '—';
  };
  for (const key of ['username', 'display_name', 'code', 'name', 'environment', 'region', 'api_server_url', 'description', 'enabled', 'must_change_password']) {
    if (before[key] !== after[key]) {
      changes.push({ field: t(`rbac.audit.fields.${key}`), before: display(before[key]), after: display(after[key]) });
    }
  }
  for (const key of ['roles', 'permissions']) {
    const oldList = record(details.before)[key];
    const newList = record(details.after)[key];
    if (!Array.isArray(oldList) && !Array.isArray(newList)) continue;
    const oldEntries: unknown[] = Array.isArray(oldList) ? oldList : [];
    const newEntries: unknown[] = Array.isArray(newList) ? newList : [];
    const removed = oldEntries.filter((entry) => !newEntries.some((other) => record(other).id === record(entry).id));
    const added = newEntries.filter((entry) => !oldEntries.some((other) => record(other).id === record(entry).id));
    if (removed.length || added.length) {
      changes.push({
        field: t(`rbac.${key}`),
        before: removed.length ? `${t('rbac.audit.removed')}: ${removed.map(auditName).join(', ')}` : '—',
        after: added.length ? `${t('rbac.audit.added')}: ${added.map(auditName).join(', ')}` : '—',
      });
    }
  }
  const members = record(details.operation).members;
  if (Array.isArray(members) && members.length) {
    const names = members.map(auditName).join(', ');
    changes.push({ field: t('rbac.audit.members'),
      before: audit.action === 'roles.members.remove' ? names : '—',
      after: audit.action === 'roles.members.add' ? names : '—' });
  }
  if (typeof details.must_change_password === 'boolean') {
    changes.push({ field: t('rbac.audit.fields.must_change_password'),
      before: t('rbac.audit.notRecorded'), after: display(details.must_change_password) });
  }
  return changes;
}

export function auditEffect(audit: Audit, t: TFunction): string {
  const details = record(audit.details);
  if (details.sessions_revoked === true || audit.action === 'users.sessions.revoke') return t('rbac.audit.sessionsRevoked');
  if (audit.action === 'auth.sessions.revoke') {
    const operation = record(details.operation);
    if (operation.all === true) return t('rbac.audit.sessionsRevoked');
    if (typeof operation.session_id === 'string' && operation.session_id) return t('rbac.audit.sessionRevoked');
  }
  if (audit.action === 'users.unlock') return t('rbac.audit.unlocked');
  if (audit.action === 'auth.login') return t('rbac.audit.loggedIn');
  if (audit.action === 'auth.logout') return t('rbac.audit.loggedOut');
  if (audit.action === 'clusters.credential.update') return t('rbac.audit.clusterCredentialUpdated');
  if (audit.action === 'clusters.delete') return t('rbac.audit.clusterRemoved');
  if (audit.action === 'namespaces.quota.update') return t('rbac.audit.namespaceQuotaSaved');
  if (audit.action === 'namespaces.delete') return t('rbac.audit.namespaceDeleted');

  const snap = record(details.target_snapshot);
  const container = strField(snap, 'container') || strField(details, 'container');
  const shell = strField(snap, 'shell') || strField(details, 'shell');
  const command = strField(snap, 'command') || strField(details, 'command');
  const host = strField(snap, 'host') || strField(details, 'host');
  const sshUser = strField(snap, 'username') || strField(details, 'username');
  const port = details.port ?? snap.port;
  const path = strField(snap, 'path') || strField(details, 'path');

  if (audit.action === 'clusters.node.ssh') {
    const endpoint = host ? `${sshUser ? `${sshUser}@` : ''}${host}${port ? `:${String(port)}` : ''}` : sshUser;
    return endpoint ? `SSH ${endpoint}` : '';
  }
  if (audit.action === 'clusters.node.ssh.exec' || audit.action === 'pods.exec.command') {
    const parts: string[] = [];
    if (container) parts.push(`container=${container}`);
    if (command) parts.push(command.length > 60 ? `${command.slice(0, 60)}...` : command);
    if (typeof details.exit_code === 'number') parts.push(`exit=${details.exit_code}`);
    return parts.join(' · ');
  }
  if (audit.action === 'pods.exec') {
    const parts: string[] = [];
    if (container) parts.push(`container=${container}`);
    if (shell) parts.push(`shell=${shell}`);
    return parts.join(' · ');
  }
  if (path && (audit.action.includes('.file.'))) {
    return path;
  }
  if (audit.action === 'workloads.scale' && typeof details.replicas === 'number') {
    return `replicas=${details.replicas}`;
  }
  return '';
}

export function safeAuditDetails(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(safeAuditDetails);
  if (!value || typeof value !== 'object') return value;
  return Object.fromEntries(Object.entries(record(value)).map(([key, item]) => [
    key, key !== 'must_change_password' && /password|token|secret|authorization/i.test(key)
      ? '[REDACTED]' : safeAuditDetails(item),
  ]));
}
