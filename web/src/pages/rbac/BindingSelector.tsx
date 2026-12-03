import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rbac, type Entry, type Page } from '@/api/modules/rbac';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Empty, ErrorNotice, Status } from '@/components/rbac/shared';

export function BindingSelector({
  kind,
  selected,
  onChange,
  onReady,
  disabled = false,
  unbounded = false,
}: {
  kind: 'roles' | 'permissions';
  selected: Entry[];
  onChange: (entries: Entry[]) => void;
  onReady: (ready: boolean) => void;
  disabled?: boolean;
  unbounded?: boolean;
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
  const entries = useMemo(() => loading ? [] : result.data?.items || [], [loading, result]);
  const total = loading ? 0 : result.data?.total || 0;
  const [expanded, setExpanded] = useState(true);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  useEffect(() => {
    const controller = new AbortController();
    onReady(false);
    async function load() {
      try {
        const data = await rbac.list<Entry>(
          kind,
          { page, page_size: size, search: search.trim() },
          controller.signal
        );
        if (!controller.signal.aborted) {
          setResult({ key, data });
          onReady(true);
        }
      } catch (reason) {
        if (!controller.signal.aborted) {
          setResult({ key, error: reason });
        }
      }
    }
    void load();
    return () => controller.abort();
  }, [kind, page, size, search, key, onReady]);
  const selectedIDs = new Set(selected.map((entry) => entry.id));
  const groups = useMemo(() => {
    const result = new Map<string, Entry[]>();
    for (const entry of entries) {
      const key =
        kind === 'permissions'
          ? entry.code.split('.').slice(0, -1).join('.') || 'other'
          : 'roles';
      result.set(key, [...(result.get(key) || []), entry]);
    }
    return [...result.entries()].sort(([left], [right]) => left.localeCompare(right));
  }, [entries, kind]);
  function toggle(values: Entry[], checked: boolean) {
    const next = new Map(selected.map((entry) => [entry.id, entry]));
    for (const entry of values) {
      if (checked && entry.enabled) next.set(entry.id, entry);
      else if (!checked) next.delete(entry.id);
    }
    onChange([...next.values()]);
  }
  return (
    <section
      className="space-y-4"
      aria-label={t(kind === 'permissions' ? 'rbac.permissionTree' : 'rbac.roleSelection')}
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="font-semibold">
            {t(kind === 'permissions' ? 'rbac.permissionTree' : 'rbac.roleSelection')}
          </h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('rbac.authorizationHint')}</p>
        </div>
        <span className="rounded-full bg-primary/10 px-3 py-1 text-xs font-medium text-primary">
          {t('rbac.selected', { count: selected.length })}
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="w-full sm:max-w-xs"
          aria-label={t('rbac.searchAuthorization')}
          placeholder={t('rbac.searchPlaceholder')}
          value={search}
          onChange={(event) => {
            setSearch(event.target.value);
            setPage(1);
          }}
        />
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={disabled || loading || !!error}
          onClick={() => toggle(entries, true)}
        >
          {t('rbac.selectVisible')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={disabled || loading || !!error}
          onClick={() => toggle(entries, false)}
        >
          {t('rbac.deselectVisible')}
        </Button>
        {kind === 'permissions' && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="sm:ml-auto"
            onClick={() => {
              setExpanded(!expanded);
              setCollapsed(new Set());
            }}
          >
            {t(expanded ? 'rbac.collapseAll' : 'rbac.expandAll')}
          </Button>
        )}
      </div>
      <ErrorNotice
        error={error}
        retry={() => {
          setRevision((value) => value + 1);
        }}
      />
      {loading ? (
        <Empty loading />
      ) : (
        !error && (
          <div
            className={`overflow-hidden rounded-md border ${
              unbounded ? '' : 'max-h-96 overflow-y-auto'
            }`}
          >
            {groups.map(([key, values]) => {
              const count = values.filter((entry) => selectedIDs.has(entry.id)).length;
              const label =
                key === 'rbac.audit'
                  ? t('rbac.audits')
                  : key.startsWith('rbac.')
                  ? t(`rbac.${key.slice(5)}`, { defaultValue: key })
                  : key;
              const open = !!search || (collapsed.has(key) ? !expanded : expanded);
              return (
                <section key={key}>
                  {kind === 'permissions' && (
                    <div className="flex items-center gap-3 border-b bg-muted/40 px-4 py-3">
                      <Checkbox
                        disabled={disabled}
                        aria-label={t('rbac.selectGroup', { name: label })}
                        checked={
                          count === values.length ? true : count ? 'indeterminate' : false
                        }
                        onCheckedChange={(value) => toggle(values, value === true)}
                      />
                      <button
                        type="button"
                        className="flex flex-1 items-center justify-between text-left text-sm font-medium"
                        aria-expanded={open}
                        onClick={() =>
                          setCollapsed((current) => {
                            const next = new Set(current);
                            if (next.has(key)) next.delete(key);
                            else next.add(key);
                            return next;
                          })
                        }
                      >
                        <span>{label}</span>
                        <span className="text-xs text-muted-foreground">
                          {count} / {values.length}{' '}
                          <span className="ml-3">{open ? '−' : '+'}</span>
                        </span>
                      </button>
                    </div>
                  )}
                  {(kind === 'roles' || open) &&
                    values.map((entry) => (
                      <label
                        key={entry.id}
                        className="flex items-center gap-3 border-b px-4 py-3 last:border-b-0 hover:bg-muted/20"
                      >
                        <Checkbox
                          checked={selectedIDs.has(entry.id)}
                          disabled={disabled || (!entry.enabled && !selectedIDs.has(entry.id))}
                          onCheckedChange={(value) => toggle([entry], value === true)}
                          aria-label={`${entry.name} · ${entry.code}`}
                        />
                        <span className="grid min-w-0 flex-1 gap-1 sm:grid-cols-2 sm:items-center sm:gap-4">
                          <span className="break-words text-sm">{entry.name}</span>
                          <code className="break-all text-xs text-muted-foreground">
                            {entry.code}
                          </code>
                        </span>
                        <Status enabled={entry.enabled} />
                      </label>
                    ))}
                </section>
              );
            })}
            {!entries.length && <Empty />}
          </div>
        )
      )}
      {!loading && !error && (
        <ServerPaginationBar
          page={page}
          pageSize={size}
          total={total}
          onPageChange={setPage}
          onPageSizeChange={(nextSize) => {
            setSize(nextSize);
            setPage(1);
          }}
        />
      )}
      {selected.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {selected.map((entry) => (
            <button
              type="button"
              key={entry.id}
              disabled={disabled}
              className="rounded-md bg-muted px-2 py-1 text-xs text-muted-foreground hover:text-foreground"
              aria-label={t('rbac.removeSelection', { name: entry.name })}
              onClick={() => toggle([entry], false)}
            >
              {entry.name} ×
            </button>
          ))}
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t('rbac.disabledAssignmentHint')}</p>
    </section>
  );
}
