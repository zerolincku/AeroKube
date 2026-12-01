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
  'namespaces.create', 'namespaces.update', 'namespaces.quota.update', 'namespaces.delete',
  'workloads.scale', 'workloads.restart', 'workloads.trigger', 'workloads.suspend',
  'workloads.rollback', 'workloads.yaml.apply', 'workloads.delete',
  'pods.delete', 'pods.exec',
  'resources.secret.reveal', 'resources.yaml.apply', 'resources.config.update', 'resources.delete',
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

export function auditPeople(audit: Audit, t: TFunction) {
  const details = record(audit.details);
  const historicalActor = audit.actor_id && [details.before, details.after].find(
    (snapshot) => entity(snapshot).id === audit.actor_id
  );
  return {
    actor: auditName(details.actor_snapshot) || auditName(historicalActor) ||
      (audit.actor_id ? t('rbac.audit.nameUnavailable') : t('rbac.audit.system')),
    target: auditName(details.target_snapshot) || auditName(details.before) ||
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
