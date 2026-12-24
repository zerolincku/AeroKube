import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Plus, RefreshCw, Search, ShieldAlert } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { useStore } from '@/store/useStore';
import { can, rbac, type Entry, type Kind, type Page, type RBACUser, type Resource } from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { Empty, ErrorNotice, Modal, PageHeader, Status } from '@/components/rbac/shared';
import { cn } from '@/lib/utils';
import { ResetPasswordDialog } from './ResourceDialogs';
import { RoleClusterScopeDialog } from './RoleClusterScopeDialog';
import { ResourceActions, type ResourceAction } from './ResourceActions';
import { ResourcePicker } from './ResourcePicker';
import { getPermissionTag, groupPermissionsByDomain, isHighRiskPermission } from './permission-meta';

function ResourceConfirmModal({ mode, kind, item, close, saved }: {
  mode: 'delete' | 'status'; kind: Kind; item: Resource; close: () => void; saved: () => void;
}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const isDelete = mode === 'delete';
  const label = 'username' in item ? item.username : isDelete ? item.code : item.name;
  return (
    <Modal
      title={t(isDelete ? 'rbac.delete' : item.enabled ? 'rbac.disableAction' : 'rbac.enableAction')}
      description={isDelete ? t('rbac.deleteWarning') : item.enabled ? t(`rbac.disable${kind}`) : t('rbac.enableHint')}
      close={close}
      busy={busy}
    >
      <p className="break-all font-medium">{label}</p>
      <ErrorNotice error={error} />
      <div className="flex justify-end gap-2">
        <Button variant="outline" disabled={busy} onClick={close}>{t('rbac.cancel')}</Button>
        <Button
          variant={isDelete || item.enabled ? 'destructive' : 'default'}
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              if (isDelete) await rbac.remove(kind, item);
              else await rbac.patch(kind, item.id, { enabled: !item.enabled, version: item.version });
              saved();
            } catch (reason) { setError(reason); } finally { setBusy(false); }
          }}
        >
          {t(isDelete ? 'rbac.confirmDelete' : 'rbac.confirm')}
        </Button>
      </div>
    </Modal>
  );
}

function PermissionsCatalog({
  items, domainFilter, onDomainFilterChange, onAction,
}: {
  items: Entry[];
  domainFilter: string;
  onDomainFilterChange: (next: string) => void;
  onAction: (mode: ResourceAction, resource: Resource) => void;
}) {
  const { t, i18n } = useTranslation();
  const isZh = i18n.resolvedLanguage === 'zh-CN';
  const allGroups = useMemo(() => groupPermissionsByDomain(items), [items]);
  const highRiskCount = useMemo(() => items.filter((e) => isHighRiskPermission(e.code)).length, [items]);
  const visibleGroups = useMemo(() => {
    if (domainFilter === 'all') return allGroups;
    if (domainFilter === 'high_risk') return groupPermissionsByDomain(items.filter((e) => isHighRiskPermission(e.code)));
    return allGroups.filter((g) => g.domain.id === domainFilter);
  }, [allGroups, domainFilter, items]);

  return (
    <div className="space-y-4 p-4">
      <div className="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          onClick={() => onDomainFilterChange('all')}
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors',
            domainFilter === 'all' ? 'border-primary/40 bg-primary/10 text-primary' : 'border-border/70 bg-background text-muted-foreground hover:bg-muted/50 hover:text-foreground',
          )}
        >
          <span>{isZh ? '全部模块' : 'All modules'}</span>
          <span className="font-mono text-[11px] opacity-75">{items.length}</span>
        </button>
        {allGroups.map(({ domain, items: groupItems }) => {
          const Icon = domain.icon;
          const active = domainFilter === domain.id;
          return (
            <button
              key={domain.id}
              type="button"
              onClick={() => onDomainFilterChange(domain.id)}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors',
                active ? 'border-primary/40 bg-primary/10 text-primary' : 'border-border/70 bg-background text-muted-foreground hover:bg-muted/50 hover:text-foreground',
              )}
            >
              <Icon className="h-3.5 w-3.5 shrink-0" />
              <span>{isZh ? domain.zh : domain.en}</span>
              <span className="font-mono text-[11px] opacity-75">{groupItems.length}</span>
            </button>
          );
        })}
        {highRiskCount > 0 && (
          <button
            type="button"
            onClick={() => onDomainFilterChange('high_risk')}
            className={cn(
              'inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors',
              domainFilter === 'high_risk'
                ? 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'
                : 'border-border/70 bg-background text-muted-foreground hover:border-rose-500/30 hover:text-rose-700 dark:hover:text-rose-300',
            )}
          >
            <ShieldAlert className="h-3.5 w-3.5 shrink-0" />
            <span>{isZh ? '高危权限' : 'High risk'}</span>
            <span className="font-mono text-[11px] opacity-75">{highRiskCount}</span>
          </button>
        )}
      </div>

      <div className="space-y-4">
        {visibleGroups.map(({ domain, items: groupItems }) => {
          const Icon = domain.icon;
          return (
            <section key={domain.id} className="overflow-hidden rounded-lg border bg-card/50">
              <div className="flex items-center justify-between gap-2 border-b bg-muted/35 px-4 py-2.5">
                <div className="flex items-center gap-2">
                  <Icon className="h-4 w-4 shrink-0 text-primary/80" />
                  <h3 className="text-sm font-medium">{isZh ? domain.zh : domain.en}</h3>
                  <Badge variant="secondary" className="h-5 px-1.5 font-mono text-[11px] font-normal">
                    {groupItems.length}
                  </Badge>
                </div>
              </div>
              <div className="grid gap-3 p-3.5 sm:grid-cols-2 xl:grid-cols-3">
                {groupItems.map((item) => {
                  const tag = getPermissionTag(item.code, isZh);
                  return (
                    <div
                      key={item.id}
                      className={cn(
                        'flex flex-col justify-between gap-3 rounded-lg border bg-background p-3.5 transition-colors hover:border-border hover:bg-muted/15',
                        !item.enabled && 'opacity-70',
                      )}
                    >
                      <div className="space-y-1.5">
                        <div className="flex items-start justify-between gap-2">
                          <Link
                            className="text-sm font-medium leading-snug text-primary hover:text-primary/80 hover:underline"
                            to={`/rbac/permissions/${item.id}`}
                          >
                            {item.name}
                          </Link>
                          <div className="flex shrink-0 items-center gap-1">
                            {tag && (
                              <Badge variant="outline" className={cn('h-5 px-1.5 text-[10px] font-medium leading-none', tag.className)}>
                                {tag.label}
                              </Badge>
                            )}
                            {item.builtin && (
                              <Badge variant="secondary" className="h-5 px-1.5 text-[10px] font-normal leading-none">
                                {t('rbac.builtin')}
                              </Badge>
                            )}
                            {!item.enabled && <Status enabled={false} />}
                          </div>
                        </div>
                        {item.description && (
                          <p className="line-clamp-2 text-xs leading-relaxed text-muted-foreground" title={item.description}>
                            {item.description}
                          </p>
                        )}
                      </div>

                      <div className="flex items-center justify-between gap-2 border-t border-border/50 pt-2.5">
                        <code className="truncate font-mono text-[11px] text-muted-foreground" title={item.code}>
                          {item.code}
                        </code>
                        <div className="shrink-0">
                          <ResourceActions navigation kind="permissions" item={item} onAction={onAction} />
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          );
        })}
      </div>
    </div>
  );
}

export default function Resources({ kind }: { kind: Kind }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(kind === 'permissions' ? 100 : 20);
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [enabled, setEnabled] = useState('');
  const [domainFilter, setDomainFilter] = useState('all');
  const [roleFilter, setRoleFilter] = useState<Entry>();
  const [choosingRole, setChoosingRole] = useState(false);
  const [dialog, setDialog] = useState<{ mode: ResourceAction; item?: Resource }>();
  const result = useRemote<Page<Resource>>(`/rbac/${kind}`, {
    page, page_size: size, search: query, enabled: enabled || undefined,
    role_id: kind === 'users' ? roleFilter?.id : undefined,
  });
  const writable = can(identity, `rbac.${kind}.write`);
  const total = result.data?.total || 0;

  function saved(resource?: Resource) {
    setDialog(resource ? { mode: 'detail', item: resource } : undefined);
    if (dialog?.mode === 'delete' && result.data?.items.length === 1 && page > 1) setPage(page - 1);
    result.reload();
    useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
    void useStore.getState().syncAuthFromStorage();
  }

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`rbac.${kind}`)} description={t(`rbac.${kind}Description`)}>
        <Button variant="outline" onClick={result.reload}><RefreshCw className="size-4" />{t('rbac.refresh')}</Button>
        {writable && (
          <Button asChild><Link to={`/rbac/${kind}/new`}><Plus className="size-4" />{t('rbac.create')}</Link></Button>
        )}
      </PageHeader>

      <div className="overflow-hidden rounded-lg border bg-card">
        <form
          className="flex flex-wrap items-center gap-3 border-b p-4"
          onSubmit={(e) => { e.preventDefault(); setPage(1); setQuery(search.trim()); }}
        >
          <Input className="max-w-sm" aria-label={t('rbac.search')} placeholder={t('rbac.searchPlaceholder')} value={search} onChange={(e) => setSearch(e.target.value)} />
          <Select value={enabled || 'all'} onValueChange={(v) => { setEnabled(v === 'all' ? '' : v); setPage(1); }}>
            <SelectTrigger aria-label={t('rbac.status')} className="w-full sm:w-40"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('rbac.allStatuses')}</SelectItem>
              <SelectItem value="true">{t('rbac.enabled')}</SelectItem>
              <SelectItem value="false">{t('rbac.disabled')}</SelectItem>
            </SelectContent>
          </Select>
          {kind === 'users' && can(identity, 'rbac.roles.read') && (
            <Button type="button" variant="outline" onClick={() => setChoosingRole(true)}>{roleFilter ? roleFilter.name : t('rbac.filterRole')}</Button>
          )}
          <Button variant="outline" type="submit"><Search className="size-4" />{t('rbac.search')}</Button>
          {(search || query || enabled || roleFilter || (kind === 'permissions' && domainFilter !== 'all')) && (
            <Button type="button" variant="ghost" onClick={() => { setSearch(''); setQuery(''); setEnabled(''); setRoleFilter(undefined); setDomainFilter('all'); setPage(1); }}>
              {t('rbac.clear')}
            </Button>
          )}
        </form>

        {result.error ? (
          <div className="p-4"><ErrorNotice error={result.error} retry={result.reload} /></div>
        ) : result.loading || !result.data?.items.length ? (
          <Empty loading={result.loading} />
        ) : kind === 'permissions' ? (
          <PermissionsCatalog
            items={result.data.items as Entry[]}
            domainFilter={domainFilter}
            onDomainFilterChange={setDomainFilter}
            onAction={(mode, resource) => setDialog({ mode, item: resource })}
          />
        ) : (
          <Table className="block lg:table">
            <TableHeader className="hidden lg:table-header-group">
              <TableRow>
                {['name', kind === 'users' ? 'username' : 'code', 'status', 'updated', 'actions'].map((label) => (
                  <TableHead key={label} className="whitespace-nowrap">{t(`rbac.${label}`)}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody className="block lg:table-row-group">
              {result.data.items.map((item) => {
                const builtin = 'builtin' in item && item.builtin;
                return (
                  <TableRow key={item.id} className="block lg:table-row">
                    <TableCell className="block h-auto break-all pt-4 font-medium whitespace-normal lg:table-cell lg:h-[var(--ui-table-row-height)] lg:py-2">
                      <Link className="text-primary hover:text-primary/80 hover:underline" to={`/rbac/${kind}/${item.id}`}>
                        {'username' in item ? item.display_name || item.username : item.name}
                      </Link>
                      {builtin && <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">{t('rbac.builtin')}</span>}
                    </TableCell>
                    <TableCell className="block h-auto break-all py-2 font-mono text-xs text-muted-foreground whitespace-normal lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      {'username' in item ? item.username : item.code}
                    </TableCell>
                    <TableCell className="block h-auto py-2 lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      <Status enabled={item.enabled} />
                      {'must_change_password' in item && item.must_change_password && (
                        <p className="mt-1 text-xs text-status-warning">{t('rbac.forcePassword')}</p>
                      )}
                    </TableCell>
                    <TableCell className="block h-auto whitespace-nowrap py-2 text-muted-foreground lg:table-cell lg:h-[var(--ui-table-row-height)]">
                      <span className="mr-2 lg:hidden">{t('rbac.updated')}</span>
                      {new Date(item.updated_at).toLocaleString()}
                    </TableCell>
                    <TableCell className="block h-auto py-3 lg:table-cell lg:h-[var(--ui-table-row-height)] lg:w-60 lg:py-2">
                      <ResourceActions navigation kind={kind} item={item} onAction={(mode, resource) => setDialog({ mode, item: resource })} />
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
        {(kind !== 'permissions' || total > size) && (
          <ServerPaginationBar page={page} pageSize={size} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setSize(n); setPage(1); }} />
        )}
      </div>

      {choosingRole && (
        <ResourcePicker kind="roles" title={t('rbac.filterRole')} close={() => setChoosingRole(false)} choose={(r) => { setRoleFilter(r as Entry); setPage(1); setChoosingRole(false); }} />
      )}
      {(dialog?.mode === 'status' || dialog?.mode === 'delete') && dialog.item && (
        <ResourceConfirmModal mode={dialog.mode} kind={kind} item={dialog.item} close={() => setDialog(undefined)} saved={saved} />
      )}
      {dialog?.mode === 'password' && dialog.item && (
        <ResetPasswordDialog user={dialog.item as RBACUser} close={() => setDialog(undefined)} saved={saved} />
      )}
      {dialog?.mode === 'scopes' && dialog.item && kind === 'roles' && (
        <RoleClusterScopeDialog role={dialog.item as Entry} close={() => setDialog(undefined)} saved={() => { setDialog(undefined); saved(); }} />
      )}
    </div>
  );
}

export function UsersPage() { return <Resources kind="users" />; }
export function RolesPage() { return <Resources kind="roles" />; }
export function PermissionsPage() { return <Resources kind="permissions" />; }
