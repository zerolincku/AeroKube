import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rbac, type Entry, type Page } from '@/api/modules/rbac';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Empty, ErrorNotice, Status } from '@/components/rbac/shared';

export function BindingSelector({ kind, selected, onChange, onReady, disabled = false, unbounded = false }: {
  kind: 'roles' | 'permissions'; selected: Entry[]; onChange: (entries: Entry[]) => void;
  onReady: (ready: boolean) => void; disabled?: boolean; unbounded?: boolean;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [revision, setRevision] = useState(0);
  const key = JSON.stringify([kind, page, size, search, revision]);
  const [result, setResult] = useState<{ key: string; data?: Page<Entry>; error?: unknown }>({ key: '' });
  const loading = result.key !== key;
  const error = loading ? undefined : result.error;
  const entries = useMemo(() => (loading ? [] : result.data?.items || []), [loading, result]);
  const total = loading ? 0 : result.data?.total || 0;
  const [expanded, setExpanded] = useState(true);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());

  useEffect(() => {
    const controller = new AbortController();
    onReady(false);
    void rbac.list<Entry>(kind, { page, page_size: size, search: search.trim() }, controller.signal)
      .then((data) => { if (!controller.signal.aborted) { setResult({ key, data }); onReady(true); } })
      .catch((reason) => { if (!controller.signal.aborted) setResult({ key, error: reason }); });
    return () => controller.abort();
  }, [kind, page, size, search, key, onReady]);

  const selectedIDs = new Set(selected.map((e) => e.id));
  const groups = useMemo(() => {
    const map = new Map<string, Entry[]>();
    for (const entry of entries) {
      const k = kind === 'permissions' ? entry.code.split('.').slice(0, -1).join('.') || 'other' : 'roles';
      map.set(k, [...(map.get(k) || []), entry]);
    }
    return [...map.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [entries, kind]);

  function toggle(values: Entry[], checked: boolean) {
    const next = new Map(selected.map((e) => [e.id, e]));
    for (const e of values) {
      if (checked && e.enabled) next.set(e.id, e);
      else if (!checked) next.delete(e.id);
    }
    onChange([...next.values()]);
  }

  const title = t(kind === 'permissions' ? 'rbac.permissionTree' : 'rbac.roleSelection');

  return (
    <section className="space-y-4" aria-label={title}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="font-semibold">{title}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('rbac.authorizationHint')}</p>
        </div>
        <span className="rounded-full bg-primary/10 px-3 py-1 text-xs font-medium text-primary">
          {t('rbac.selected', { count: selected.length })}
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Input className="w-full sm:max-w-xs" aria-label={t('rbac.searchAuthorization')} placeholder={t('rbac.searchPlaceholder')} value={search} onChange={(e) => { setSearch(e.target.value); setPage(1); }} />
        <Button type="button" size="sm" variant="ghost" disabled={disabled || loading || !!error} onClick={() => toggle(entries, true)}>{t('rbac.selectVisible')}</Button>
        <Button type="button" size="sm" variant="ghost" disabled={disabled || loading || !!error} onClick={() => toggle(entries, false)}>{t('rbac.deselectVisible')}</Button>
        {kind === 'permissions' && (
          <Button type="button" size="sm" variant="ghost" className="sm:ml-auto" onClick={() => { setExpanded(!expanded); setCollapsed(new Set()); }}>
            {t(expanded ? 'rbac.collapseAll' : 'rbac.expandAll')}
          </Button>
        )}
      </div>

      <ErrorNotice error={error} retry={() => setRevision((v) => v + 1)} />
      {loading ? <Empty loading /> : !error && (
        <div className={`overflow-hidden rounded-md border ${unbounded ? '' : 'max-h-96 overflow-y-auto'}`}>
          {groups.map(([gKey, values]) => {
            const count = values.filter((e) => selectedIDs.has(e.id)).length;
            const label = gKey === 'rbac.audit' ? t('rbac.audits') : gKey.startsWith('rbac.') ? t(`rbac.${gKey.slice(5)}`, { defaultValue: gKey }) : gKey;
            const open = !!search || (collapsed.has(gKey) ? !expanded : expanded);
            return (
              <section key={gKey}>
                {kind === 'permissions' && (
                  <div className="flex items-center gap-3 border-b bg-muted/40 px-4 py-3">
                    <Checkbox disabled={disabled} aria-label={t('rbac.selectGroup', { name: label })} checked={count === values.length ? true : count ? 'indeterminate' : false} onCheckedChange={(v) => toggle(values, v === true)} />
                    <button
                      type="button"
                      className="flex flex-1 items-center justify-between text-left text-sm font-medium"
                      aria-expanded={open}
                      onClick={() => setCollapsed((cur) => { const next = new Set(cur); if (next.has(gKey)) next.delete(gKey); else next.add(gKey); return next; })}
                    >
                      <span>{label}</span>
                      <span className="text-xs text-muted-foreground">{count} / {values.length} <span className="ml-3">{open ? '−' : '+'}</span></span>
                    </button>
                  </div>
                )}
                {(kind === 'roles' || open) && values.map((entry) => (
                  <label key={entry.id} className="flex items-center gap-3 border-b px-4 py-3 last:border-b-0 hover:bg-muted/20">
                    <Checkbox
                      checked={selectedIDs.has(entry.id)}
                      disabled={disabled || (!entry.enabled && !selectedIDs.has(entry.id))}
                      onCheckedChange={(v) => toggle([entry], v === true)}
                      aria-label={`${entry.name} · ${entry.code}`}
                    />
                    <span className="grid min-w-0 flex-1 gap-1 sm:grid-cols-2 sm:items-center sm:gap-4">
                      <span className="break-words text-sm">{entry.name}</span>
                      <code className="break-all text-xs text-muted-foreground">{entry.code}</code>
                    </span>
                    <Status enabled={entry.enabled} />
                  </label>
                ))}
              </section>
            );
          })}
          {!entries.length && <Empty />}
        </div>
      )}

      {!loading && !error && (
        <ServerPaginationBar page={page} pageSize={size} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setSize(n); setPage(1); }} />
      )}
      {selected.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {selected.map((entry) => (
            <button key={entry.id} type="button" disabled={disabled} className="rounded-md bg-muted px-2 py-1 text-xs text-muted-foreground hover:text-foreground" aria-label={t('rbac.removeSelection', { name: entry.name })} onClick={() => toggle([entry], false)}>
              {entry.name} ×
            </button>
          ))}
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t('rbac.disabledAssignmentHint')}</p>
    </section>
  );
}
