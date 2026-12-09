import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { can, rbac, type Entry, type Page, type RBACUser } from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Empty, ErrorNotice, Modal, PageHeader, Status } from '@/components/rbac/shared';

export default function RoleMembersPage() {
  const { roleId = '' } = useParams();
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const readable = can(identity, 'rbac.users.read') && can(identity, 'rbac.roles.read');
  const writable = readable && can(identity, 'rbac.users.write');
  const [assigned, setAssigned] = useState(true);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<Map<string, RBACUser>>(new Map());
  const [confirmation, setConfirmation] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const role = useRemote<Entry>(readable ? `/rbac/roles/${roleId}` : null);
  const members = useRemote<Page<RBACUser>>(readable ? `/rbac/roles/${roleId}/users` : null, {
    page, page_size: size, search: query, assigned,
  });

  function reload(clearSelection = false) {
    if (clearSelection) setSelected(new Map());
    role.reload();
    members.reload();
    setError(undefined);
  }

  function toggle(users: RBACUser[], checked: boolean) {
    setSelected((cur) => {
      const next = new Map(cur);
      for (const u of users) { if (checked) next.set(u.id, u); else next.delete(u.id); }
      return next;
    });
  }

  if (!readable) return <PageHeader title="403" description={t('rbac.forbidden')} />;
  const shown = members.data?.items || [];
  const count = shown.filter((u) => selected.has(u.id)).length;
  const tabKey = assigned ? 'assigned' : 'unassigned';

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('rbac.memberManagement')} description={role.data ? `${role.data.name} · ${role.data.code}` : role.loading ? t('rbac.loading') : undefined}>
        <Button variant="outline" asChild><Link to={`/rbac/roles/${roleId}`}>{t('rbac.backToRole')}</Link></Button>
        <Button variant="outline" disabled={busy} onClick={() => reload()}>{t('rbac.refresh')}</Button>
      </PageHeader>
      <ErrorNotice error={role.error} retry={role.reload} />
      <p className="text-sm text-muted-foreground">{t('rbac.memberDeltaHint')}</p>

      <Tabs
        className="gap-0 rounded-lg border bg-card"
        value={tabKey}
        onValueChange={(v) => { setAssigned(v === 'assigned'); setPage(1); setSelected(new Map()); setError(undefined); }}
      >
        <div className="border-b px-4">
          <TabsList variant="line" aria-label={t('rbac.members')} className="h-12 gap-5">
            <TabsTrigger value="assigned">{t('rbac.allocatedMembers')}</TabsTrigger>
            <TabsTrigger value="unassigned">{t('rbac.unallocatedMembers')}</TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value={tabKey}>
          <form className="flex flex-wrap gap-2 border-b p-4" onSubmit={(e) => { e.preventDefault(); setPage(1); setQuery(search.trim()); }}>
            <Input className="max-w-sm" aria-label={t('rbac.searchMembers')} placeholder={t('rbac.searchMembers')} value={search} onChange={(e) => setSearch(e.target.value)} />
            <Button type="submit" variant="outline">{t('rbac.search')}</Button>
            <Button type="button" variant="ghost" onClick={() => { setSearch(''); setQuery(''); setPage(1); }}>{t('rbac.clear')}</Button>
            {writable && (
              <Button
                type="button"
                variant={assigned ? 'destructive' : 'default'}
                disabled={!selected.size || selected.size > 100 || !role.data || !!members.error || members.loading || busy}
                onClick={() => setConfirmation(true)}
              >
                {t(assigned ? 'rbac.removeMembers' : 'rbac.addMembers', { count: selected.size })}
              </Button>
            )}
          </form>

          {selected.size > 0 && (
            <div className="flex max-h-36 flex-wrap items-center gap-2 overflow-y-auto border-b p-3 text-sm">
              <span>{t('rbac.selected', { count: selected.size })}</span>
              {[...selected.values()].map((u) => (
                <button key={u.id} className="rounded border px-2 py-1 text-xs" aria-label={t('rbac.removeSelection', { name: u.username })} onClick={() => toggle([u], false)}>
                  {u.username} ×
                </button>
              ))}
              <Button size="sm" variant="ghost" onClick={() => setSelected(new Map())}>{t('rbac.clearSelection')}</Button>
            </div>
          )}
          {selected.size > 100 && <p role="alert" className="px-4 py-3 text-sm text-destructive">{t('rbac.memberLimit')}</p>}

          <ErrorNotice error={members.error} retry={members.reload} />
          {members.loading ? <Empty loading /> : members.error ? null : !shown.length ? <Empty /> : (
            <Table>
              <TableHeader>
                <TableRow>
                  {writable && (
                    <TableHead className="w-10">
                      <Checkbox
                        aria-label={t('rbac.selectPage')}
                        checked={count === shown.length ? true : count ? 'indeterminate' : false}
                        onCheckedChange={(v) => toggle(shown, v === true)}
                      />
                    </TableHead>
                  )}
                  <TableHead>{t('rbac.username')}</TableHead>
                  <TableHead>{t('rbac.displayName')}</TableHead>
                  <TableHead>{t('rbac.status')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {shown.map((u) => (
                  <TableRow key={u.id}>
                    {writable && (
                      <TableCell>
                        <Checkbox aria-label={t('rbac.selectUser', { name: u.username })} checked={selected.has(u.id)} onCheckedChange={(v) => toggle([u], v === true)} />
                      </TableCell>
                    )}
                    <TableCell className="break-all font-medium whitespace-normal"><Link className="hover:underline" to={`/rbac/users/${u.id}`}>{u.username}</Link></TableCell>
                    <TableCell className="break-words whitespace-normal">{u.display_name || '—'}</TableCell>
                    <TableCell><Status enabled={u.enabled} /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          {!members.loading && !members.error && (
            <ServerPaginationBar page={page} pageSize={size} total={members.data?.total || 0} onPageChange={setPage} onPageSizeChange={(n) => { setSize(n); setPage(1); }} />
          )}
        </TabsContent>
      </Tabs>

      {confirmation && (
        <Modal title={t(assigned ? 'rbac.removeMembers' : 'rbac.addMembers', { count: selected.size })} description={t('rbac.memberDeltaHint')} close={() => setConfirmation(false)} busy={busy}>
          <ul className="max-h-60 divide-y overflow-y-auto rounded-md border px-3 text-sm">
            {[...selected.values()].map((u) => <li key={u.id} className="break-words py-2">{u.display_name || u.username} · {u.username}</li>)}
          </ul>
          <ErrorNotice error={error} retry={() => { setConfirmation(false); reload(true); }} />
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={busy} onClick={() => setConfirmation(false)}>{t('rbac.cancel')}</Button>
            <Button
              disabled={busy || !!error}
              variant={assigned ? 'destructive' : 'default'}
              onClick={async () => {
                if (!role.data || busy || error || !selected.size || selected.size > 100) return;
                setBusy(true);
                try {
                  await rbac.changeRoleMembers(role.data, [...selected.values()], !assigned);
                  setConfirmation(false); setPage(1); reload(true);
                  useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
                  void useStore.getState().syncAuthFromStorage();
                } catch (reason) { setError(reason); } finally { setBusy(false); }
              }}
            >
              {t('rbac.confirm')}
            </Button>
          </div>
        </Modal>
      )}
    </div>
  );
}
