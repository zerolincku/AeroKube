import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Boxes, ChevronDown, ChevronRight, Eye, KeyRound, Network, Server, Shield, Sparkles, type LucideIcon } from 'lucide-react';
import { rbac, type Entry, type Page } from '@/api/modules/rbac';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Empty, ErrorNotice, Status } from '@/components/rbac/shared';
import { cn } from '@/lib/utils';

type PermDomain = {
  id: string;
  zh: string;
  en: string;
  icon: LucideIcon;
  match: (code: string) => boolean;
};

const PERM_DOMAINS: PermDomain[] = [
  { id: 'infra', zh: '容器基础设施', en: 'Container Infrastructure', icon: Server, match: (c) => /^(clusters|namespaces|nodes)\./.test(c) },
  { id: 'workloads', zh: '工作负载与容器', en: 'Workloads & Pods', icon: Boxes, match: (c) => /^(workloads|pods)\./.test(c) },
  { id: 'resources', zh: '网络、配置与存储', en: 'Network, Config & Storage', icon: Network, match: (c) => c.startsWith('resources.') },
  { id: 'ai', zh: 'AI 运维助手', en: 'AI Operations Assistant', icon: Sparkles, match: (c) => c.startsWith('ai.') },
  { id: 'rbac', zh: '访问控制（RBAC）', en: 'Access Control (RBAC)', icon: Shield, match: (c) => c.startsWith('rbac.') },
];

const FALLBACK_DOMAIN: PermDomain = { id: 'other', zh: '其他自定义权限', en: 'Custom Permissions', icon: KeyRound, match: () => true };

const HIGH_RISK_CODES = new Set(['nodes.ssh', 'pods.exec', 'resources.secrets.read', 'resources.secrets.write']);

function resolvePermissionDomain(code: string): PermDomain {
  return PERM_DOMAINS.find((d) => d.match(code)) ?? FALLBACK_DOMAIN;
}

function getPermissionTag(code: string, isZh: boolean): { label: string; className: string } | null {
  if (HIGH_RISK_CODES.has(code)) {
    return {
      label: isZh ? '高危' : 'High Risk',
      className: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300',
    };
  }
  if (code.endsWith('.write')) {
    return {
      label: isZh ? '管理' : 'Write',
      className: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    };
  }
  if (code.endsWith('.read')) {
    return {
      label: isZh ? '只读' : 'Read',
      className: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    };
  }
  if (code.endsWith('.use')) {
    return {
      label: isZh ? '使用' : 'Use',
      className: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    };
  }
  return null;
}

function isStandardReadPermission(entry: Entry): boolean {
  return entry.enabled && entry.code.endsWith('.read') && !HIGH_RISK_CODES.has(entry.code);
}

export function BindingSelector({ kind, selected, onChange, onReady, disabled = false, unbounded = false }: {
  kind: 'roles' | 'permissions'; selected: Entry[]; onChange: (entries: Entry[]) => void;
  onReady: (ready: boolean) => void; disabled?: boolean; unbounded?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const isZh = i18n.resolvedLanguage === 'zh-CN';
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(kind === 'permissions' ? 100 : 20);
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

  const selectedIDs = useMemo(() => new Set(selected.map((e) => e.id)), [selected]);

  const permGroups = useMemo(() => {
    if (kind !== 'permissions') return [];
    const buckets = new Map<string, { domain: PermDomain; items: Entry[] }>();
    for (const entry of entries) {
      const domain = resolvePermissionDomain(entry.code);
      const bucket = buckets.get(domain.id) ?? { domain, items: [] };
      bucket.items.push(entry);
      buckets.set(domain.id, bucket);
    }
    const order = [...PERM_DOMAINS.map((d) => d.id), FALLBACK_DOMAIN.id];
    const rank = (code: string) => (code.endsWith('.read') ? 0 : code.endsWith('.use') ? 1 : code.endsWith('.write') ? 2 : 3);
    return order
      .map((id) => buckets.get(id))
      .filter((b): b is { domain: PermDomain; items: Entry[] } => Boolean(b))
      .map((b) => ({
        ...b,
        items: [...b.items].sort((a, c) => {
          const pa = a.code.split('.').slice(0, -1).join('.');
          const pc = c.code.split('.').slice(0, -1).join('.');
          return pa.localeCompare(pc) || rank(a.code) - rank(c.code) || a.code.localeCompare(c.code);
        }),
      }));
  }, [entries, kind]);

  function toggle(values: Entry[], checked: boolean) {
    const next = new Map(selected.map((e) => [e.id, e]));
    for (const e of values) {
      if (checked && e.enabled) next.set(e.id, e);
      else if (!checked) next.delete(e.id);
    }
    onChange([...next.values()]);
  }

  function applyReadOnly(values: Entry[]) {
    const next = new Map(selected.map((e) => [e.id, e]));
    for (const e of values) {
      if (isStandardReadPermission(e)) next.set(e.id, e);
      else next.delete(e.id);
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
        <Input
          className="w-full sm:max-w-xs"
          aria-label={t('rbac.searchAuthorization')}
          placeholder={t('rbac.searchPlaceholder')}
          value={search}
          onChange={(e) => { setSearch(e.target.value); setPage(1); }}
        />
        {kind === 'permissions' && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled || loading || !!error || !entries.some(isStandardReadPermission)}
            onClick={() => applyReadOnly(entries)}
          >
            <Eye className="mr-1.5 h-3.5 w-3.5 text-sky-600 dark:text-sky-400" />
            {isZh ? '一键只读' : 'Read-only preset'}
          </Button>
        )}
        <Button type="button" size="sm" variant="ghost" disabled={disabled || loading || !!error} onClick={() => toggle(entries, true)}>
          {t('rbac.selectVisible')}
        </Button>
        <Button type="button" size="sm" variant="ghost" disabled={disabled || loading || !!error} onClick={() => toggle(entries, false)}>
          {t('rbac.deselectVisible')}
        </Button>
        {kind === 'permissions' && (
          <Button type="button" size="sm" variant="ghost" className="sm:ml-auto" onClick={() => { setExpanded(!expanded); setCollapsed(new Set()); }}>
            {t(expanded ? 'rbac.collapseAll' : 'rbac.expandAll')}
          </Button>
        )}
      </div>

      <ErrorNotice error={error} retry={() => setRevision((v) => v + 1)} />

      {loading ? <Empty loading /> : !error && (
        kind === 'permissions' ? (
          <div className={cn('space-y-3', !unbounded && 'max-h-[34rem] overflow-y-auto pr-1')}>
            {permGroups.map(({ domain, items }) => {
              const Icon = domain.icon;
              const label = isZh ? domain.zh : domain.en;
              const count = items.filter((e) => selectedIDs.has(e.id)).length;
              const allSelected = count === items.length && items.length > 0;
              const hasReadItems = items.some(isStandardReadPermission);
              const open = !!search || (collapsed.has(domain.id) ? !expanded : expanded);
              return (
                <section key={domain.id} className="overflow-hidden rounded-lg border bg-card/50">
                  <div className="flex items-center gap-2.5 border-b bg-muted/35 px-3.5 py-2.5">
                    <Checkbox
                      disabled={disabled}
                      aria-label={t('rbac.selectGroup', { name: label })}
                      checked={allSelected ? true : count > 0 ? 'indeterminate' : false}
                      onCheckedChange={(v) => toggle(items, v === true)}
                    />
                    <button
                      type="button"
                      className="flex min-w-0 flex-1 items-center gap-2 text-left"
                      aria-expanded={open}
                      onClick={() => setCollapsed((cur) => { const next = new Set(cur); if (next.has(domain.id)) next.delete(domain.id); else next.add(domain.id); return next; })}
                    >
                      <Icon className="h-4 w-4 shrink-0 text-primary/80" />
                      <span className="truncate text-sm font-medium">{label}</span>
                      <Badge variant={count > 0 ? 'secondary' : 'outline'} className="ml-1 h-5 px-1.5 font-mono text-[11px] font-normal">
                        {count} / {items.length}
                      </Badge>
                    </button>
                    {!disabled && hasReadItems && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-xs text-muted-foreground hover:text-foreground"
                        onClick={() => applyReadOnly(items)}
                      >
                        {isZh ? '仅只读' : 'Read only'}
                      </Button>
                    )}
                    <button
                      type="button"
                      aria-label={open ? t('rbac.collapseAll') : t('rbac.expandAll')}
                      className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
                      onClick={() => setCollapsed((cur) => { const next = new Set(cur); if (next.has(domain.id)) next.delete(domain.id); else next.add(domain.id); return next; })}
                    >
                      {open ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
                    </button>
                  </div>

                  {open && (
                    <div className="grid gap-2.5 p-3 sm:grid-cols-2 xl:grid-cols-3">
                      {items.map((entry) => {
                        const checked = selectedIDs.has(entry.id);
                        const itemDisabled = disabled || (!entry.enabled && !checked);
                        const tag = getPermissionTag(entry.code, isZh);
                        return (
                          <label
                            key={entry.id}
                            className={cn(
                              'flex items-start gap-2.5 rounded-md border p-3 transition-colors',
                              itemDisabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer',
                              checked
                                ? 'border-primary/50 bg-primary/5 shadow-2xs'
                                : 'border-border/70 bg-background hover:border-border hover:bg-muted/25',
                            )}
                          >
                            <Checkbox
                              className="mt-0.5 shrink-0"
                              checked={checked}
                              disabled={itemDisabled}
                              onCheckedChange={(v) => toggle([entry], v === true)}
                              aria-label={`${entry.name} · ${entry.code}`}
                            />
                            <div className="min-w-0 flex-1 space-y-1">
                              <div className="flex items-start justify-between gap-2">
                                <span className="text-[13px] font-medium leading-snug text-foreground">{entry.name}</span>
                                <div className="flex shrink-0 items-center gap-1">
                                  {tag && (
                                    <Badge variant="outline" className={cn('h-4.5 px-1.5 text-[10px] font-medium leading-none', tag.className)}>
                                      {tag.label}
                                    </Badge>
                                  )}
                                  {!entry.enabled && <Status enabled={false} />}
                                </div>
                              </div>
                              {entry.description && (
                                <p className="line-clamp-2 text-xs leading-relaxed text-muted-foreground" title={entry.description}>
                                  {entry.description}
                                </p>
                              )}
                              <code className="block truncate font-mono text-[11px] text-muted-foreground/80">{entry.code}</code>
                            </div>
                          </label>
                        );
                      })}
                    </div>
                  )}
                </section>
              );
            })}
            {!entries.length && <div className="rounded-md border"><Empty /></div>}
          </div>
        ) : (
          <div className={`overflow-hidden rounded-md border ${unbounded ? '' : 'max-h-96 overflow-y-auto'}`}>
            {entries.map((entry) => (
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
            {!entries.length && <Empty />}
          </div>
        )
      )}

      {!loading && !error && (kind === 'roles' || total > size) && (
        <ServerPaginationBar page={page} pageSize={size} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setSize(n); setPage(1); }} />
      )}

      {selected.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {selected.map((entry) => (
            <button
              key={entry.id}
              type="button"
              disabled={disabled}
              className="inline-flex items-center gap-1 rounded-full border bg-muted/60 px-2.5 py-0.5 text-xs text-muted-foreground transition-colors hover:border-destructive/40 hover:text-foreground"
              aria-label={t('rbac.removeSelection', { name: entry.name })}
              onClick={() => toggle([entry], false)}
            >
              <span>{entry.name}</span>
              <span className="opacity-60">×</span>
            </button>
          ))}
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t('rbac.disabledAssignmentHint')}</p>
    </section>
  );
}
