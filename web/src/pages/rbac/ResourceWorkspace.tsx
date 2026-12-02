import { useState } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ArrowLeft } from 'lucide-react';
import { can, type Kind, type Resource, type Entry, type RBACUser } from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { ErrorNotice, PageHeader, Status } from '@/components/rbac/shared';
import Loading from '@/components/Loading';
import { AccountRoleEditor } from './AccountRoleEditor';
import { PermissionEditor } from './PermissionEditor';
import { DetailDialog, ResetPasswordDialog, UserSecurity } from './ResourceDialogs';
import { RoleClusterScopeDialog } from './RoleClusterScopeDialog';

export default function ResourceWorkspace({ kind }: { kind: Kind }) {
  const { resourceId } = useParams();
  const [query, setQuery] = useSearchParams();
  const navigate = useNavigate();
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const [resetPassword, setResetPassword] = useState(false);
  const [dataScopesOpen, setDataScopesOpen] = useState(false);
  const isNew = resourceId === 'new';
  const readable = can(identity, `rbac.${kind}.read`);
  const result = useRemote<Resource>(readable && !isNew ? `/rbac/${kind}/${resourceId}` : null);
  const record = result.data;
  const builtin = record && 'builtin' in record && record.builtin;
  const writable = can(identity, `rbac.${kind}.write`) && !builtin;
  const back = () => navigate(`/rbac/${kind}`);
  const saved = () => {
    useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
    void useStore.getState().syncAuthFromStorage();
    if (isNew) back();
    else result.reload();
  };
  if (!readable || (isNew && !writable))
    return <ErrorNotice error={new Error(t('rbac.forbidden'))} />;
  if (!isNew && result.loading) return <Loading scope="content" />;
  if (result.error) return <ErrorNotice error={result.error} retry={result.reload} />;
  if (!isNew && !record) return null;
  return (
    <div className="ui-page-stack">
      <Link
        to={`/rbac/${kind}`}
        className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft className="size-4" />
        {t(`rbac.${kind}`)}
      </Link>
      <PageHeader title={record
                  ? 'username' in record
                    ? record.display_name || record.username
                    : record.name
                  : t('rbac.createResource', { resource: t(`rbac.${kind}`) })}
        description={record ? 'username' in record ? record.username : record.code : undefined}
        badges={<>
              {record && <Status enabled={record.enabled} />}
              {builtin && (
                <span className="rounded border px-2 py-0.5 text-xs text-muted-foreground">
                  {t('rbac.builtin')}
                </span>
              )}
        </>}
      >
          {kind === 'roles' && record && can(identity, 'rbac.roles.read') && (
            <Button variant="outline" onClick={() => setDataScopesOpen(true)}>
              {t('rbac.dataScopes')}
            </Button>
          )}
          {kind === 'roles' && record && can(identity, 'rbac.users.read') && (
            <Button asChild variant="outline">
              <Link to={`/rbac/roles/${record.id}/members`}>{t('rbac.memberManagement')}</Link>
            </Button>
          )}
          {kind === 'users' && record && writable && (
            <Button variant="outline" onClick={() => setResetPassword(true)}>
              {t('rbac.resetPassword')}
            </Button>
          )}
      </PageHeader>
      <div className="rounded-lg border bg-card p-4">
        {builtin && (
          <p className="mb-6 rounded-md bg-muted p-4 text-sm text-muted-foreground">
            {t(kind === 'roles' ? 'rbac.superadminHint' : 'rbac.builtinHint')}
          </p>
        )}
        {writable ? (
          kind === 'permissions' ? (
            <PermissionEditor
              key={record?.version || 'new'}
              inline
              item={record as Entry | undefined}
              close={back}
              saved={saved}
            />
          ) : (
            <AccountRoleEditor
              key={`${resourceId}:${record?.version}`}
              inline
              kind={kind}
              item={record}
              initialTab={
                query.get('tab') === 'access'
                  ? 'access'
                  : query.get('tab') === 'security' && kind === 'users'
                  ? 'security'
                  : 'details'
              }
              onTabChange={(tab) =>
                setQuery(tab === 'details' ? {} : { tab }, { replace: true })
              }
              close={back}
              saved={saved}
              security={
                kind === 'users' && record ? (
                  <UserSecurity user={record as RBACUser} />
                ) : undefined
              }
            />
          )
        ) : (
          record && (
            <DetailDialog inline kind={kind} item={record} close={back} onAction={() => {}} />
          )
        )}
      </div>
      {record && (
        <p className="break-all text-xs text-muted-foreground">
          ID {record.id} <span className="mx-2">·</span>
          {t('rbac.updated')} {new Date(record.updated_at).toLocaleString()}
        </p>
      )}
      {resetPassword && record && (
        <ResetPasswordDialog
          user={record as RBACUser}
          close={() => setResetPassword(false)}
          saved={() => {
            setResetPassword(false);
            saved();
          }}
        />
      )}
      {dataScopesOpen && record && kind === 'roles' && (
        <RoleClusterScopeDialog
          role={record as Entry}
          close={() => setDataScopesOpen(false)}
          saved={() => {
            setDataScopesOpen(false);
            saved();
          }}
        />
      )}
    </div>
  );
}

export function UserWorkspace() {
  return <ResourceWorkspace kind="users" />;
}
export function RoleWorkspace() {
  return <ResourceWorkspace kind="roles" />;
}
export function PermissionWorkspace() {
  return <ResourceWorkspace kind="permissions" />;
}
