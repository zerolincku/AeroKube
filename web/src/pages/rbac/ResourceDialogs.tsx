import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  rbac,
  can,
  type Entry,
  type Kind,
  type Page,
  type RBACUser,
  type Resource,
  type Session,
  type LoginState,
} from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { Check, Empty, ErrorNotice, Field, Modal, Status } from '@/components/rbac/shared';
import { ResourceActions, type ResourceAction } from './ResourceActions';
import { Link } from 'react-router-dom';
import { EditorSurface } from '@/components/rbac/EditorSurface';

export { AssignmentDialog } from './AssignmentDialog';

export function ResetPasswordDialog({
  user,
  close,
  saved,
}: {
  user: RBACUser;
  close: () => void;
  saved: () => void;
}) {
  const { t } = useTranslation();
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [required, setRequired] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  return (
    <Modal
      title={t('rbac.resetPassword')}
      description={t('rbac.resetWarning')}
      close={close}
      busy={busy}
    >
      <form
        className="space-y-4"
        onSubmit={async (event) => {
          event.preventDefault();
          if (password !== confirm) {
            setError(new Error(t('rbac.passwordMismatch')));
            return;
          }
          setBusy(true);
          try {
            await rbac.resetPassword(user, password, required);
            saved();
          } catch (reason) {
            setError(reason);
          } finally {
            setBusy(false);
          }
        }}
      >
        <ErrorNotice error={error} />
        <Field
          name="new-password"
          type="password"
          autoComplete="new-password"
          label={t('rbac.newPassword')}
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          minLength={12}
          maxLength={72}
          required
          disabled={busy}
        />
        <Field
          name="confirm-password"
          type="password"
          autoComplete="new-password"
          label={t('rbac.confirmPassword')}
          value={confirm}
          onChange={(event) => setConfirm(event.target.value)}
          required
          disabled={busy}
        />
        <p className="text-xs text-muted-foreground">{t('rbac.passwordHint')}</p>
        <Check
          checked={required}
          onChange={setRequired}
          disabled={busy}
          label={t('rbac.forcePassword')}
        />
        <Button disabled={busy} type="submit">
          {t('rbac.resetPassword')}
        </Button>
      </form>
    </Modal>
  );
}

export function UserSecurity({ user }: { user: RBACUser }) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const sessions = useRemote<Session[]>(`/rbac/users/${user.id}/sessions`);
  const lock = useRemote<LoginState>(`/rbac/users/${user.id}/login-state`);
  const [action, setAction] = useState<'unlock' | 'revoke'>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  return (
    <section className="space-y-3 border-t pt-4">
      <h3 className="font-medium">{t('rbac.security')}</h3>
      <ErrorNotice
        error={sessions.error || lock.error || error}
        retry={() => {
          setError(undefined);
          sessions.reload();
          lock.reload();
        }}
      />
      {lock.data && (
        <p className="text-sm text-muted-foreground">
          {t('rbac.failedAttempts', { count: lock.data.failures })} · {t('rbac.lockedUntil')}:{' '}
          {lock.data.locked_until ? new Date(lock.data.locked_until).toLocaleString() : '—'}
        </p>
      )}
      {sessions.loading ? (
        <Empty loading />
      ) : (
        <ul className="space-y-2 text-xs">
          {sessions.data?.map((session) => (
            <li key={session.id} className="rounded-md border p-2">
              <span className="font-mono">{session.id}</span>
              <div>
                {t('rbac.expires')}: {new Date(session.expires_at).toLocaleString()}
              </div>
            </li>
          ))}
        </ul>
      )}
      {can(identity, 'rbac.users.write') && (
        <div className="flex gap-2">
          <Button variant="outline" onClick={() => setAction('unlock')}>
            {t('rbac.unlock')}
          </Button>
          <Button variant="outline" onClick={() => setAction('revoke')}>
            {t('rbac.revokeAll')}
          </Button>
        </div>
      )}
      {action && (
        <div className="rounded-lg border border-amber-500/40 p-3 text-sm">
          <p>{t(action === 'unlock' ? 'rbac.unlockWarning' : 'rbac.revokeWarning')}</p>
          <div className="mt-3 flex gap-2">
            <Button
              disabled={busy}
              onClick={async () => {
                setBusy(true);
                setError(undefined);
                try {
                  if (action === 'unlock') await rbac.unlock(user);
                  else await rbac.revokeUserSessions(user);
                  setAction(undefined);
                  sessions.reload();
                  lock.reload();
                  await useStore.getState().syncAuthFromStorage();
                } catch (reason) {
                  setError(reason);
                } finally {
                  setBusy(false);
                }
              }}
            >
              {t('rbac.confirm')}
            </Button>
            <Button variant="outline" disabled={busy} onClick={() => setAction(undefined)}>
              {t('rbac.cancel')}
            </Button>
          </div>
        </div>
      )}
    </section>
  );
}

function RoleMembers({ id }: { id: string }) {
  const { t } = useTranslation();
  const result = useRemote<Page<RBACUser>>(`/rbac/roles/${id}/users`, {
    page: 1,
    page_size: 5,
  });
  return (
    <section className="space-y-3 border-t pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">
          {t('rbac.members')} · {result.data?.total || 0}
        </h3>
        <Button variant="outline" asChild>
          <Link to={`/rbac/roles/${id}/members`}>{t('rbac.memberManagement')}</Link>
        </Button>
      </div>
      <ErrorNotice error={result.error} retry={result.reload} />
      {result.loading ? (
        <Empty loading />
      ) : (
        <ul>
          {result.data?.items.map((user) => (
            <li
              key={user.id}
              className="flex flex-wrap justify-between gap-2 border-b py-2 text-sm"
            >
              <span>
                {user.display_name || user.username} · {user.username}
              </span>
              <Status enabled={user.enabled} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function DetailDialog({
  kind,
  item,
  close,
  onAction,
  inline = false,
}: {
  kind: Kind;
  item: Resource;
  close: () => void;
  onAction: (action: ResourceAction, resource: Resource) => void;
  inline?: boolean;
}) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const result = useRemote<Resource>(`/rbac/${kind}/${item.id}`);
  const bindings = useRemote<Entry[]>(
    kind === 'permissions'
      ? null
      : `/rbac/${kind}/${item.id}/${kind === 'users' ? 'roles' : 'permissions'}`
  );
  const effective = useRemote<string[]>(
    kind === 'users' ? `/rbac/users/${item.id}/permissions` : null
  );
  return (
    <EditorSurface
      inline={inline}
      title={`${t('rbac.details')} · ${'username' in item ? item.username : item.name}`}
      close={close}
    >
      <ErrorNotice
        error={result.error || bindings.error || effective.error}
        retry={() => {
          result.reload();
          bindings.reload();
          effective.reload();
        }}
      />
      {result.loading ? (
        <Empty loading />
      ) : (
        result.data && (
          <div className="space-y-4">
            {!inline && (
              <ResourceActions kind={kind} item={result.data} onAction={onAction} detail />
            )}
            <dl className="grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 text-sm">
              <dt>{t(kind === 'users' ? 'rbac.username' : 'rbac.code')}</dt>
              <dd className="break-all">
                {'username' in result.data ? result.data.username : result.data.code}
              </dd>
              <dt>{t('rbac.name')}</dt>
              <dd className="break-words">
                {'username' in result.data ? result.data.display_name || '—' : result.data.name}
              </dd>
              <dt>ID</dt>
              <dd className="break-all font-mono">{result.data.id}</dd>
              <dt>{t('rbac.version')}</dt>
              <dd>{result.data.version}</dd>
              <dt>{t('rbac.created')}</dt>
              <dd>{new Date(result.data.created_at).toLocaleString()}</dd>
              <dt>{t('rbac.status')}</dt>
              <dd>
                <Status enabled={result.data.enabled} />
              </dd>
              {'description' in result.data && (
                <>
                  <dt>{t('rbac.description')}</dt>
                  <dd className="break-words">{result.data.description || '—'}</dd>
                </>
              )}
            </dl>
            {kind !== 'permissions' && (
              <section className="border-t pt-4">
                <h3 className="mb-2 font-medium">
                  {t(kind === 'users' ? 'rbac.roles' : 'rbac.permissions')}
                </h3>
                {bindings.loading ? (
                  <Empty loading />
                ) : (
                  <div className="flex max-h-48 flex-wrap gap-2 overflow-auto">
                    {bindings.data?.map((entry) => (
                      <span key={entry.id} className="rounded-md border px-2 py-1 text-xs">
                        {entry.name} · {entry.code}{' '}
                        {!entry.enabled && `(${t('rbac.disabled')})`}
                      </span>
                    ))}
                    {!bindings.error && !bindings.data?.length && <Empty />}
                  </div>
                )}
              </section>
            )}
            {kind === 'users' && (
              <>
                <section>
                  <h3 className="mb-2 font-medium">{t('rbac.effectivePermissions')}</h3>
                  <div className="flex max-h-48 flex-wrap gap-2 overflow-auto">
                    {effective.data?.map((permission) => (
                      <code key={permission} className="rounded bg-muted px-2 py-1 text-xs">
                        {permission}
                      </code>
                    ))}
                    {effective.loading && <Empty loading />}
                    {!effective.error && !effective.data?.length && !effective.loading && <Empty />}
                  </div>
                </section>
                <UserSecurity user={result.data as RBACUser} />
              </>
            )}
            {kind === 'roles' && can(identity, 'rbac.users.read') && (
              <RoleMembers id={item.id} />
            )}
          </div>
        )
      )}
    </EditorSurface>
  );
}
