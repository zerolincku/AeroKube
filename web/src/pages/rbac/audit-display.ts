import type { TFunction } from 'i18next';
import type { Audit } from '@/api/modules/rbac';

export const auditActions = [
  'bootstrap', 'auth.login', 'auth.logout', 'auth.profile.update', 'auth.change_password',
  'auth.sessions.revoke', 'users.create', 'users.update', 'users.delete', 'users.unlock',
  'users.reset_password', 'user.password.reset', 'users.sessions.revoke', 'users.bindings.replace',
  'roles.create', 'roles.update', 'roles.delete', 'roles.bindings.replace',
  'roles.members.add', 'roles.members.remove', 'permissions.create', 'permissions.update',
  'permissions.delete',
  'clusters.create', 'clusters.update', 'clusters.credential.update', 'clusters.sync', 'clusters.delete',
  'clusters.node.cordon', 'clusters.node.drain', 'clusters.node.update', 'clusters.node.yaml.apply',
  'clusters.node.ssh', 'clusters.node.ssh.profile.delete', 'clusters.node.ssh.host_key.reset',
  'clusters.node.ssh.exec', 'nodes.ssh.file.upload', 'nodes.ssh.file.download',
  'nodes.ssh.file.mkdir', 'nodes.ssh.file.delete', 'nodes.ssh.file.rename',
  'nodes.ssh.file.write', 'nodes.ssh.file.archive',
  'namespaces.create', 'namespaces.update', 'namespaces.quota.update', 'namespaces.yaml.apply',
  'namespaces.psa.update', 'namespaces.delete',
  'workloads.scale', 'workloads.restart', 'workloads.trigger', 'workloads.suspend',
  'workloads.rollback', 'workloads.yaml.apply', 'workloads.quick_update',
  'workloads.job.rerun', 'workloads.job.cleanup', 'workloads.delete',
  'pods.delete', 'pods.evict', 'pods.force_delete', 'pods.yaml.apply', 'pods.ephemeral_container.create',
  'pods.port_forward', 'pods.port_forward.http',
  'pods.exec', 'pods.exec.command', 'pods.file.upload', 'pods.file.download',
  'pods.file.mkdir', 'pods.file.delete', 'pods.file.rename', 'pods.file.write', 'pods.file.archive',
  'resources.secret.reveal', 'resources.yaml.apply', 'resources.yaml.update',
  'resources.config.update', 'resources.pvc.resize', 'resources.storageclass.set_default', 'resources.delete',
  'crds.delete', 'crds.object.apply', 'crds.object.delete',
  'helm.release.rollback', 'helm.release.uninstall',
  'rbac.role.scopes.update',
] as const;

export const record = (value: unknown): Record<string, unknown> =>
  value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};

const entity = (value: unknown) => {
  const s = record(value);
  return record(s.user || s.resource || value);
};

const pick = (objs: Record<string, unknown>[], ...keys: string[]): string => {
  for (const obj of objs) {
    for (const k of keys) {
      const v = obj[k];
      if (typeof v === 'string' && v.trim()) return v.trim();
    }
  }
  return '';
};

export function auditName(value: unknown): string {
  const s = entity(value);
  const name = typeof s.display_name === 'string' ? s.display_name : s.name;
  const code = typeof s.username === 'string' ? s.username : s.code;
  return [name, code].filter((p, i, arr) => typeof p === 'string' && p && arr.indexOf(p) === i).join(' · ');
}

export const auditAction = (action: string, t: TFunction) =>
  (auditActions as readonly string[]).includes(action) ? t(`rbac.audit.actions.${action.replaceAll('.', '_')}`) : t('rbac.audit.unknownAction');

export type AuditTargetParts = { primary: string; secondary?: string; full: string };

function extractK8sContext(details: Record<string, unknown>) {
  const sources = [record(details.target_snapshot), details];
  return {
    cluster: pick(sources, 'cluster', 'cluster_code'),
    ns: pick(sources, 'namespace'),
    pod: pick(sources, 'pod', 'pod_name'),
    node: pick(sources, 'node', 'node_name'),
    host: pick(sources, 'host'),
    kind: pick(sources, 'kind'),
    resName: pick(sources, 'resource', 'resource_name'),
  };
}

export function auditActorShort(audit: Audit, t: TFunction): { label: string; title: string } {
  const details = record(audit.details);
  const hist = audit.actor_id && [details.before, details.after].find((s) => entity(s).id === audit.actor_id);
  const username = pick([entity(details.actor_snapshot), entity(hist)], 'username', 'code');
  const full = auditPeople(audit, t).actor;
  return { label: username || full, title: full };
}

export function auditTargetParts(audit: Audit, t: TFunction): AuditTargetParts {
  const details = record(audit.details);
  const { cluster, ns, pod, node, host, kind, resName } = extractK8sContext(details);
  if (pod) return { primary: pod, secondary: [cluster, ns].filter(Boolean).join(' / ') || undefined, full: [cluster, ns, pod].filter(Boolean).join('/') };
  if (node) return { primary: node, secondary: [cluster, host && host !== node ? host : ''].filter(Boolean).join(' · ') || undefined, full: [cluster, node].filter(Boolean).join('/') };
  if (resName) return { primary: resName, secondary: [cluster, ns, kind].filter(Boolean).join(' / ') || undefined, full: [cluster, ns, kind, resName].filter(Boolean).join('/') };
  if (typeof audit.target_id === 'string' && audit.target_id.includes('/')) {
    const segs = audit.target_id.split('/').filter(Boolean);
    return segs.length >= 2
      ? { primary: segs[segs.length - 1], secondary: segs.slice(0, -1).join(' / '), full: audit.target_id }
      : { primary: audit.target_id, full: audit.target_id };
  }
  const ents = [entity(details.target_snapshot), entity(details.before), entity(details.after)];
  const code = pick(ents, 'username', 'code'), displayName = pick(ents, 'display_name', 'name');
  const full = auditPeople(audit, t).target;
  return code && displayName && code !== displayName ? { primary: code, secondary: displayName, full } : { primary: code || displayName || full, full };
}

export function auditPeople(audit: Audit, t: TFunction) {
  const details = record(audit.details);
  const hist = audit.actor_id && [details.before, details.after].find((s) => entity(s).id === audit.actor_id);
  const { cluster, ns, pod, node, host, kind, resName } = extractK8sContext(details);
  const k8sTarget = pod ? [cluster, ns, pod].filter(Boolean).join('/')
    : node ? (() => { const b = [cluster, node].filter(Boolean).join('/'); return host && host !== node ? `${b} (${host})` : b; })()
    : resName ? [cluster, ns, kind, resName].filter(Boolean).join('/')
    : typeof audit.target_id === 'string' && audit.target_id.includes('/') ? audit.target_id : '';
  return {
    actor: auditName(details.actor_snapshot) || auditName(hist) || (audit.actor_id ? t('rbac.audit.nameUnavailable') : t('rbac.audit.system')),
    target: k8sTarget || auditName(details.target_snapshot) || auditName(details.before) || auditName(details.after) || t('rbac.audit.nameUnavailable'),
  };
}

export type AuditChange = { field: string; before: string; after: string };

const AUDIT_FIELDS = ['username', 'display_name', 'code', 'name', 'environment', 'region', 'api_server_url', 'description', 'enabled', 'must_change_password'] as const;

export function auditChanges(audit: Audit, t: TFunction): AuditChange[] {
  const details = record(audit.details);
  const before = entity(details.before), after = entity(details.after);
  const changes: AuditChange[] = [];
  const display = (v: unknown) => typeof v === 'boolean' ? t(v ? 'rbac.audit.yes' : 'rbac.audit.no') : typeof v === 'string' && v ? v : '—';

  for (const key of AUDIT_FIELDS) {
    if (before[key] !== after[key]) changes.push({ field: t(`rbac.audit.fields.${key}`), before: display(before[key]), after: display(after[key]) });
  }
  for (const key of ['roles', 'permissions'] as const) {
    const oldL = record(details.before)[key], newL = record(details.after)[key];
    if (!Array.isArray(oldL) && !Array.isArray(newL)) continue;
    const oldArr: unknown[] = Array.isArray(oldL) ? oldL : [], newArr: unknown[] = Array.isArray(newL) ? newL : [];
    const removed = oldArr.filter((e) => !newArr.some((o) => record(o).id === record(e).id));
    const added = newArr.filter((e) => !oldArr.some((o) => record(o).id === record(e).id));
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
    changes.push({ field: t('rbac.audit.members'), before: audit.action === 'roles.members.remove' ? names : '—', after: audit.action === 'roles.members.add' ? names : '—' });
  }
  if (typeof details.must_change_password === 'boolean') {
    changes.push({ field: t('rbac.audit.fields.must_change_password'), before: t('rbac.audit.notRecorded'), after: display(details.must_change_password) });
  }
  return changes;
}

const SIMPLE_EFFECTS: Record<string, string> = {
  'users.unlock': 'rbac.audit.unlocked',
  'auth.login': 'rbac.audit.loggedIn',
  'auth.logout': 'rbac.audit.loggedOut',
  'clusters.credential.update': 'rbac.audit.clusterCredentialUpdated',
  'clusters.delete': 'rbac.audit.clusterRemoved',
  'namespaces.quota.update': 'rbac.audit.namespaceQuotaSaved',
  'namespaces.delete': 'rbac.audit.namespaceDeleted',
};

export function auditEffect(audit: Audit, t: TFunction): string {
  const details = record(audit.details);
  if (details.sessions_revoked === true || audit.action === 'users.sessions.revoke') return t('rbac.audit.sessionsRevoked');
  if (audit.action === 'auth.sessions.revoke') {
    const op = record(details.operation);
    if (op.all === true) return t('rbac.audit.sessionsRevoked');
    if (typeof op.session_id === 'string' && op.session_id) return t('rbac.audit.sessionRevoked');
  }
  if (SIMPLE_EFFECTS[audit.action]) return t(SIMPLE_EFFECTS[audit.action]);

  const sources = [record(details.target_snapshot), details];
  const container = pick(sources, 'container'), shell = pick(sources, 'shell'), command = pick(sources, 'command');
  const host = pick(sources, 'host'), sshUser = pick(sources, 'username'), path = pick(sources, 'path');
  const port = details.port ?? record(details.target_snapshot).port;

  if (audit.action === 'clusters.node.ssh') {
    const endpoint = host ? `${sshUser ? `${sshUser}@` : ''}${host}${port ? `:${String(port)}` : ''}` : sshUser;
    return endpoint ? `SSH ${endpoint}` : '';
  }
  if (audit.action === 'clusters.node.ssh.exec' || audit.action === 'pods.exec.command') {
    return [
      container && `container=${container}`,
      command && (command.length > 60 ? `${command.slice(0, 60)}...` : command),
      typeof details.exit_code === 'number' && `exit=${details.exit_code}`,
    ].filter(Boolean).join(' · ');
  }
  if (audit.action === 'pods.exec') return [container && `container=${container}`, shell && `shell=${shell}`].filter(Boolean).join(' · ');
  if (path && audit.action.includes('.file.')) return path;
  if (audit.action === 'workloads.scale' && typeof details.replicas === 'number') return `replicas=${details.replicas}`;
  return '';
}

export function safeAuditDetails(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(safeAuditDetails);
  if (!value || typeof value !== 'object') return value;
  return Object.fromEntries(Object.entries(record(value)).map(([k, v]) => [
    k, k !== 'must_change_password' && /password|token|secret|authorization/i.test(k) ? '[REDACTED]' : safeAuditDetails(v),
  ]));
}
