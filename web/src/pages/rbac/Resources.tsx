import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, RefreshCw, Search } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { useStore } from '@/store/useStore';
import {
  can,
  rbac,
  type Entry,
  type Kind,
  type Page,
  type RBACUser,
  type Resource,
} from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import {
  Empty,
  ErrorNotice,
  Modal,
  PageHeader,
  Status,
} from '@/components/rbac/shared';
import { ResetPasswordDialog } from './ResourceDialogs';
import { RoleClusterScopeDialog } from './RoleClusterScopeDialog';
import { ResourceActions, type ResourceAction } from './ResourceActions';
import { ResourcePicker } from './ResourcePicker';
import { Link } from 'react-router-dom';

function DeleteDialog({
  kind,
  item,
  close,
  saved,
}: {
  kind: Kind;
  item: Resource;
  close: () => void;
  saved: () => void;
}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  return (
    <Modal
      title={t('rbac.delete')}
      close={close}
      busy={busy}
      description={t('rbac.deleteWarning')}
    >
      <p className="break-all font-medium">{'username' in item ? item.username : item.code}</p>
      <ErrorNotice error={error} />
      <div className="flex justify-end gap-2">
        <Button variant="outline" disabled={busy} onClick={close}>
          {t('rbac.cancel')}
        </Button>
        <Button
          variant="destructive"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              await rbac.remove(kind, item);
              saved();
            } catch (reason) {
              setError(reason);
            } finally {
              setBusy(false);
            }
          }}
        >
          {t('rbac.confirmDelete')}
        </Button>
      </div>
    </Modal>
  );
}

function StatusDialog({
  kind,
  item,
  close,
  saved,
}: {
  kind: Kind;
  item: Resource;
  close: () => void;
  saved: () => void;
}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  return (
    <Modal
      title={t(item.enabled ? 'rbac.disableAction' : 'rbac.enableAction')}
      close={close}
      busy={busy}
      description={item.enabled ? t(`rbac.disable${kind}`) : t('rbac.enableHint')}
    >
      <p className="break-all font-medium">{'username' in item ? item.username : item.name}</p>
      <ErrorNotice error={error} />
      <div className="flex justify-end gap-2">
        <Button variant="outline" disabled={busy} onClick={close}>
          {t('rbac.cancel')}
        </Button>
        <Button
          variant={item.enabled ? 'destructive' : 'default'}
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              await rbac.patch(kind, item.id, {
                enabled: !item.enabled,
                version: item.version,
              });
              saved();
            } catch (reason) {
              setError(reason);
            } finally {
              setBusy(false);
            }
          }}
        >
          {t('rbac.confirm')}
        </Button>
      </div>
    </Modal>
  );
}

export default function Resources({ kind }: { kind: Kind }) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [enabled, setEnabled] = useState('');
  const [roleFilter, setRoleFilter] = useState<Entry>();
  const [choosingRole, setChoosingRole] = useState(false);
  const [dialog, setDialog] = useState<{
    mode: ResourceAction;
    item?: Resource;
  }>();
  const result = useRemote<Page<Resource>>(`/rbac/${kind}`, {
    page,
    page_size: size,
    search: query,
    enabled: enabled || undefined,
    role_id: kind === 'users' ? roleFilter?.id : undefined,
  });
  const writable = can(identity, `rbac.${kind}.write`);
  function saved(resource?: Resource) {
    setDialog(resource ? { mode: 'detail', item: resource } : undefined);
    if (dialog?.mode === 'delete' && result.data?.items.length === 1 && page > 1)
      setPage(page - 1);
    result.reload();
    useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
    void useStore.getState().syncAuthFromStorage();
  }
  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`rbac.${kind}`)} description={t(`rbac.${kind}Description`)}>
        <Button variant="outline" onClick={result.reload}>
          <RefreshCw className="size-4" />
          {t('rbac.refresh')}
        </Button>
        {writable && (
          <Button asChild>
            <Link to={`/rbac/${kind}/new`}>
              <Plus className="size-4" />
              {t('rbac.create')}
            </Link>
          </Button>
        )}
      </PageHeader>
      <div className="overflow-hidden rounded-lg border bg-card">
        <form
          className="flex flex-wrap items-center gap-3 border-b p-4"
          onSubmit={(event) => {
            event.preventDefault();
            setPage(1);
            setQuery(search.trim());
          }}
        >
          <Input
            className="max-w-sm"
            aria-label={t('rbac.search')}
            placeholder={t('rbac.searchPlaceholder')}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <Select
            value={enabled || 'all'}
            onValueChange={(value) => {
              setEnabled(value === 'all' ? '' : value);
              setPage(1);
            }}
          >
            <SelectTrigger aria-label={t('rbac.status')} className="w-full sm:w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('rbac.allStatuses')}</SelectItem>
              <SelectItem value="true">{t('rbac.enabled')}</SelectItem>
              <SelectItem value="false">{t('rbac.disabled')}</SelectItem>
            </SelectContent>
          </Select>
          {kind === 'users' && can(identity, 'rbac.roles.read') && (
            <Button type="button" variant="outline" onClick={() => setChoosingRole(true)}>
              {roleFilter ? roleFilter.name : t('rbac.filterRole')}
            </Button>
          )}
          <Button variant="outline" type="submit">
            <Search className="size-4" />
            {t('rbac.search')}
          </Button>
          {(search || query || enabled || roleFilter) && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setSearch('');
                setQuery('');
                setEnabled('');
                setRoleFilter(undefined);
                setPage(1);
              }}
            >
              {t('rbac.clear')}
            </Button>
          )}
        </form>
        {result.error ? (
          <div className="p-4">
            <ErrorNotice error={result.error} retry={result.reload} />
          </div>
        ) : result.loading || !result.data?.items.length ? (
          <Empty loading={result.loading} />
        ) : (
          <Table className="block lg:table">
            <TableHeader className="hidden lg:table-header-group">
              <TableRow>
                {[
                  'name',
                  kind === 'users' ? 'username' : 'code',
                  'status',
                  'updated',
                  'actions',
                ].map((label) => (
                  <TableHead key={label} className="whitespace-nowrap">
                    {t(`rbac.${label}`)}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody className="block lg:table-row-group">
              {result.data.items.map((item) => {
                const builtin = 'builtin' in item && item.builtin;
                return (
                  <TableRow
                    key={item.id}
                    className="block lg:table-row"
                  >
                    <TableCell className="block h-auto break-all pt-4 font-medium whitespace-normal lg:table-cell lg:h-[var(--ui-table-row-height)] lg:py-2">
                      <Link
                        className="text-foreground hover:text-primary hover:underline"
                        to={`/rbac/${kind}/${item.id}`}
                      >
                        {'username' in item ? item.display_name || item.username : item.name}
                      </Link>
                      {builtin && (
                        <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
                          {t('rbac.builtin')}
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="block h-auto break-all py-2 font-mono text-xs text-muted-foreground whitespace-normal lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      {'username' in item ? item.username : item.code}
                    </TableCell>
                    <TableCell className="block h-auto py-2 lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      <Status enabled={item.enabled} />
                      {'must_change_password' in item && item.must_change_password && (
                        <p className="mt-1 text-xs text-status-warning">
                          {t('rbac.forcePassword')}
                        </p>
                      )}
                    </TableCell>
                    <TableCell className="block h-auto whitespace-nowrap py-2 text-muted-foreground lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      <span className="mr-2 lg:hidden">{t('rbac.updated')}</span>
                      {new Date(item.updated_at).toLocaleString()}
                    </TableCell>
                    <TableCell className="block h-auto py-3 lg:table-cell lg:h-[var(--ui-table-row-height)] lg:w-60 lg:py-2">
                      <ResourceActions
                        navigation
                        kind={kind}
                        item={item}
                        onAction={(mode, resource) => setDialog({ mode, item: resource })}
                      />
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
        <ServerPaginationBar
          page={page}
          pageSize={size}
          total={result.data?.total || 0}
          onPageChange={setPage}
          onPageSizeChange={(nextSize) => {
            setSize(nextSize);
            setPage(1);
          }}
        />
      </div>
      {choosingRole && (
        <ResourcePicker
          kind="roles"
          title={t('rbac.filterRole')}
          close={() => setChoosingRole(false)}
          choose={(resource) => {
            setRoleFilter(resource as Entry);
            setPage(1);
            setChoosingRole(false);
          }}
        />
      )}
      {dialog?.mode === 'status' && dialog.item && (
        <StatusDialog
          kind={kind}
          item={dialog.item}
          close={() => setDialog(undefined)}
          saved={saved}
        />
      )}
      {dialog?.mode === 'delete' && dialog.item && (
        <DeleteDialog
          kind={kind}
          item={dialog.item}
          close={() => setDialog(undefined)}
          saved={saved}
        />
      )}
      {dialog?.mode === 'password' && dialog.item && (
        <ResetPasswordDialog
          user={dialog.item as RBACUser}
          close={() => setDialog(undefined)}
          saved={saved}
        />
      )}
      {dialog?.mode === 'scopes' && dialog.item && kind === 'roles' && (
        <RoleClusterScopeDialog
          role={dialog.item as Entry}
          close={() => setDialog(undefined)}
          saved={() => {
            setDialog(undefined);
            saved();
          }}
        />
      )}
    </div>
  );
}

export function UsersPage() {
  return <Resources kind="users" />;
}
export function RolesPage() {
  return <Resources kind="roles" />;
}
export function PermissionsPage() {
  return <Resources kind="permissions" />;
}
