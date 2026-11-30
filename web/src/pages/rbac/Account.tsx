import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useStore } from '@/store/useStore';
import { rbac, type Session } from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { Button } from '@/components/ui/button';
import { Empty, ErrorNotice, Field, PageHeader } from '@/components/rbac/shared';
import { useUnsavedChanges } from '@/hooks/use-unsaved-changes';

export default function Account() {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const [name, setName] = useState(identity?.user.display_name || '');
  const [originalName, setOriginalName] = useState(identity?.user.display_name || '');
  const [profileVersion, setProfileVersion] = useState(identity?.user.version || 0);
  const [current, setCurrent] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [revoke, setRevoke] = useState<Session | 'all'>();
  const forced = identity?.user.must_change_password;
  const sessions = useRemote<Session[]>(forced ? null : '/auth/sessions');
  const { guard, confirmReload } = useUnsavedChanges(name !== originalName || !!current || !!password || !!confirm);
  if (!identity) return null;
  async function saveProfile(event: React.FormEvent) {
    event.preventDefault();
    if (!identity || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const updated = await rbac.profile(profileVersion, name);
      setProfileVersion(updated.version);
      setName(updated.display_name);
      setOriginalName(updated.display_name);
      await useStore.getState().syncAuthFromStorage();
      useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(false);
    }
  }
  async function changePassword(event: React.FormEvent) {
    event.preventDefault();
    if (!identity || busy) return;
    if (password !== confirm) {
      setError(new Error(t('rbac.passwordMismatch')));
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      await rbac.password(identity.user.version, current, password);
      useStore.getState().handleUnauthorized();
      useStore.getState().addToast({ description: t('rbac.loginAgain'), variant: 'success' });
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="ui-page-stack">
      {guard}
      <PageHeader title={t('rbac.account')} description={t('rbac.accountDescription')} />
      {forced && (
        <div
          role="alert"
          className="rounded-xl border border-amber-500/40 bg-amber-500/10 p-4 text-sm"
        >
          {t('rbac.passwordRequired')}
        </div>
      )}
      <ErrorNotice
        error={error}
        retry={busy ? undefined : () => confirmReload(() => {
          void useStore
            .getState()
            .syncAuthFromStorage()
            .then(() => {
              const currentUser = useStore.getState().identity?.user;
              if (currentUser) {
                setName(currentUser.display_name);
                setOriginalName(currentUser.display_name);
                setProfileVersion(currentUser.version);
                setError(undefined);
              }
            });
        })}
      />
      <div className="grid gap-4 lg:grid-cols-2">
        {!forced && (
          <form className="space-y-4 rounded-lg border bg-card p-4" onSubmit={saveProfile}>
            <h2 className="font-semibold">{t('rbac.profile')}</h2>
            <Field
              name="username"
              label={t('rbac.username')}
              autoComplete="username"
              value={identity.user.username}
              disabled
            />
            <Field
              name="display-name"
              label={t('rbac.displayName')}
              autoComplete="name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={128}
              disabled={busy}
            />
            <Button type="submit" disabled={busy}>
              {t('rbac.save')}
            </Button>
          </form>
        )}
        <form className="space-y-4 rounded-lg border bg-card p-4" onSubmit={changePassword}>
          <h2 className="font-semibold">{t('rbac.changePassword')}</h2>
          <Field
            name="current-password"
            label={t('rbac.currentPassword')}
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(event) => setCurrent(event.target.value)}
            required
            disabled={busy}
          />
          <Field
            name="new-password"
            label={t('rbac.newPassword')}
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            minLength={12}
            maxLength={72}
            required
            disabled={busy}
          />
          <Field
            name="confirm-password"
            label={t('rbac.confirmPassword')}
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(event) => setConfirm(event.target.value)}
            required
            disabled={busy}
          />
          <p className="text-xs text-muted-foreground">
            {t('rbac.passwordHint')} {t('rbac.resetWarning')}
          </p>
          <Button type="submit" disabled={busy}>
            {t('rbac.changePassword')}
          </Button>
        </form>
      </div>
      {!forced && (
        <section className="space-y-4 rounded-lg border bg-card p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="font-semibold">{t('rbac.sessions')}</h2>
            <div className="flex gap-2">
              <Button variant="outline" disabled={busy} onClick={sessions.reload}>
                {t('rbac.refresh')}
              </Button>
              <Button variant="outline" disabled={busy} onClick={() => setRevoke('all')}>
                {t('rbac.revokeAll')}
              </Button>
            </div>
          </div>
          <ErrorNotice error={sessions.error} retry={sessions.reload} />
          {sessions.loading ? (
            <Empty loading />
          ) : (
            <ul className="divide-y">
              {sessions.data?.map((session) => (
                <li
                  key={session.id}
                  className="flex flex-wrap items-center justify-between gap-3 py-4"
                >
                  <div className="text-sm">
                    <p className="break-all font-mono">
                      {session.id}{' '}
                      {session.current && (
                        <span className="ml-2 font-sans text-primary">
                          {t('rbac.currentSession')}
                        </span>
                      )}
                    </p>
                    <p className="mt-1 text-xs text-muted-foreground">
                      {t('rbac.created')}: {new Date(session.created_at).toLocaleString()} ·{' '}
                      {t('rbac.expires')}: {new Date(session.expires_at).toLocaleString()}
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() => setRevoke(session)}
                  >
                    {t('rbac.revoke')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {revoke && (
            <div className="rounded-lg border border-amber-500/40 p-4">
              <p className="text-sm">{t('rbac.revokeWarning')}</p>
              <div className="mt-3 flex gap-2">
                <Button
                  disabled={busy}
                  onClick={async () => {
                    setBusy(true);
                    setError(undefined);
                    try {
                      await rbac.revokeOwnSession(revoke === 'all' ? undefined : revoke.id);
                      if (revoke === 'all' || revoke.current)
                        useStore.getState().handleUnauthorized();
                      else {
                        setRevoke(undefined);
                        sessions.reload();
                      }
                    } catch (reason) {
                      setError(reason);
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  {t('rbac.confirm')}
                </Button>
                <Button variant="outline" disabled={busy} onClick={() => setRevoke(undefined)}>
                  {t('rbac.cancel')}
                </Button>
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
