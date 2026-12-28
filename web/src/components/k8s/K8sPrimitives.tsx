import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowDown, ArrowUp, ArrowUpDown, Check, Clock, Copy, Eye, Lock, Network, Pencil, Plus, RefreshCw, Search, Sparkles, Trash2, X } from 'lucide-react';
import { toast } from 'sonner';
import type { Cluster } from '@/api/modules/clusters';
import { YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import type { K8sEventItem, WorkloadKind } from '@/api/modules/k8sResources';
import { formatDateTime } from '@/lib/format';
import { cn } from '@/lib/utils';
import { compareTableSortValues, type TableSortState } from '@/lib/table-sort';
import { useHasGlobalScopeBar } from '@/components/clusters/TopNavScopeContext';
import { useCloseOnAiOpen } from '@/hooks/use-close-on-ai-open';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { CardContent } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { EmptyState } from '@/components/ui/empty-state';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { StatusBadge } from '@/components/ui/status-badge';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';

export interface K8sColumn<T> {
  header: ReactNode;
  headClassName?: string;
  cellClassName?: string;
  render: (item: T) => ReactNode;
  sortKey?: string;
  sortValue?: (item: T) => string | number;
}

export type K8sSortState = TableSortState;

export function K8sDataTable<T>({
  columns, items, rowKey, loading, emptyIcon, emptyTitle, emptyDescription,
  minWidth = 'min-w-[1000px] table-fixed', dimOnLoading, roundedBorder,
  selectable, selectedKeys, onSelectionChange, defaultSort,
  sort, onSortChange, manualSort, rowClassName,
}: {
  columns: K8sColumn<T>[];
  items: T[];
  rowKey: (item: T) => string;
  loading: boolean;
  emptyIcon: ReactNode;
  emptyTitle: string;
  emptyDescription: string;
  minWidth?: string;
  dimOnLoading?: boolean;
  roundedBorder?: boolean;
  selectable?: boolean;
  selectedKeys?: Set<string>;
  onSelectionChange?: (keys: Set<string>) => void;
  defaultSort?: K8sSortState;
  sort?: K8sSortState | null;
  onSortChange?: (next: K8sSortState | null) => void;
  manualSort?: boolean;
  rowClassName?: (item: T) => string | undefined;
}) {
  const { t } = useTranslation();
  const [internalSort, setInternalSort] = useState<K8sSortState | null>(defaultSort ?? null);
  const isControlled = onSortChange !== undefined;
  const sortState = isControlled ? (sort ?? null) : internalSort;
  const isManual = manualSort ?? isControlled;

  const sortedItems = useMemo(() => {
    if (isManual || !sortState) return items;
    const col = columns.find((c) => c.sortKey === sortState.key);
    if (!col) return items;
    const dir = sortState.dir === 'asc' ? 1 : -1;
    return [...items].sort((a, b) => {
      const va = col.sortValue ? col.sortValue(a) : (a as Record<string, unknown>)[sortState.key];
      const vb = col.sortValue ? col.sortValue(b) : (b as Record<string, unknown>)[sortState.key];
      return compareTableSortValues(
        va as string | number | undefined | null,
        vb as string | number | undefined | null,
      ) * dir;
    });
  }, [items, columns, sortState, isManual]);

  const toggleSort = (sortKey: string) => {
    const computeNext = (prev: K8sSortState | null): K8sSortState | null => {
      if (!prev || prev.key !== sortKey) return { key: sortKey, dir: 'asc' };
      if (prev.dir === 'asc') return { key: sortKey, dir: 'desc' };
      return null;
    };
    if (isControlled) {
      onSortChange(computeNext(sortState));
    } else {
      setInternalSort(computeNext);
    }
  };

  const visibleKeys = useMemo(() => sortedItems.map((it) => rowKey(it)), [sortedItems, rowKey]);
  const selectedCountOnPage = useMemo(
    () => (selectable && selectedKeys ? visibleKeys.filter((k) => selectedKeys.has(k)).length : 0),
    [selectable, selectedKeys, visibleKeys],
  );
  const allSelected = Boolean(selectable && visibleKeys.length > 0 && selectedCountOnPage === visibleKeys.length);
  const someSelected = Boolean(selectable && selectedCountOnPage > 0 && selectedCountOnPage < visibleKeys.length);

  const handleToggleAll = (checked: boolean | 'indeterminate') => {
    if (!onSelectionChange) return;
    const next = new Set(selectedKeys ?? []);
    if (checked === true) {
      visibleKeys.forEach((k) => next.add(k));
    } else {
      visibleKeys.forEach((k) => next.delete(k));
    }
    onSelectionChange(next);
  };

  const handleToggleRow = (key: string, checked: boolean | 'indeterminate') => {
    if (!onSelectionChange) return;
    const next = new Set(selectedKeys ?? []);
    if (checked === true) next.add(key);
    else next.delete(key);
    onSelectionChange(next);
  };

  if (!loading && items.length === 0) {
    return (
      <CardContent className="py-12">
        <EmptyState icon={emptyIcon} title={emptyTitle} description={emptyDescription} />
      </CardContent>
    );
  }

  return (
    <div className={roundedBorder ? 'overflow-x-auto rounded-lg border' : 'overflow-x-auto'}>
      <Table className={minWidth}>
        <TableHeader>
          <TableRow>
            {selectable && (
              <TableHead className="w-10 px-3">
                <Checkbox
                  aria-label={t('k8sResources.table.selectAll', { defaultValue: 'Select all rows' })}
                  checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                  onCheckedChange={handleToggleAll}
                />
              </TableHead>
            )}
            {columns.map((c, i) => {
              const sortable = Boolean(c.sortKey);
              const active = sortable && sortState?.key === c.sortKey;
              return (
                <TableHead key={i} className={cn(minWidth.includes('table-fixed') && 'overflow-hidden', c.headClassName)}>
                  {sortable && c.sortKey ? (
                    <button
                      type="button"
                      onClick={() => toggleSort(c.sortKey!)}
                      className={cn(
                        'inline-flex max-w-full min-w-0 items-center gap-1 text-left font-medium transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded',
                        active && 'text-foreground',
                      )}
                    >
                      <span className="truncate">{c.header}</span>
                      {active && sortState?.dir === 'asc' ? (
                        <ArrowUp className="h-3.5 w-3.5 shrink-0 text-primary" />
                      ) : active && sortState?.dir === 'desc' ? (
                        <ArrowDown className="h-3.5 w-3.5 shrink-0 text-primary" />
                      ) : (
                        <ArrowUpDown className="h-3.5 w-3.5 shrink-0 opacity-45" />
                      )}
                    </button>
                  ) : (
                    c.header
                  )}
                </TableHead>
              );
            })}
          </TableRow>
        </TableHeader>
        <TableBody className={dimOnLoading ? (loading ? 'opacity-60 transition-opacity' : 'transition-opacity') : undefined}>
          {loading && items.length === 0 ? (
            <TableRow>
              <TableCell colSpan={columns.length + (selectable ? 1 : 0)} className="h-24 text-center text-muted-foreground">
                {t('rbac.loading')}
              </TableCell>
            </TableRow>
          ) : (
            sortedItems.map((item) => {
              const key = rowKey(item);
              const isSelected = Boolean(selectable && selectedKeys?.has(key));
              return (
                <TableRow
                  key={key}
                  data-state={isSelected ? 'selected' : undefined}
                  className={rowClassName?.(item)}
                >
                  {selectable && (
                    <TableCell className="w-10 px-3">
                      <Checkbox
                        aria-label={t('k8sResources.table.selectRow', { defaultValue: 'Select row {{key}}', key })}
                        checked={isSelected}
                        onCheckedChange={(checked) => handleToggleRow(key, checked)}
                      />
                    </TableCell>
                  )}
                  {columns.map((c, i) => (
                    <TableCell key={i} className={cn(minWidth.includes('table-fixed') && 'overflow-hidden', c.cellClassName)}>
                      {c.render(item)}
                    </TableCell>
                  ))}
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>
    </div>
  );
}

export type AutoRefreshInterval = 'off' | '5000' | '15000' | '30000';

export function AutoRefreshControl({
  value, onChange, onRefresh, disabled = false, className,
}: {
  value: AutoRefreshInterval;
  onChange: (next: AutoRefreshInterval) => void;
  onRefresh?: () => void;
  disabled?: boolean;
  className?: string;
}) {
  const { t } = useTranslation();

  useEffect(() => {
    if (disabled || value === 'off' || !onRefresh) return;
    const ms = Number(value);
    if (!Number.isFinite(ms) || ms <= 0) return;
    const timer = window.setInterval(() => {
      onRefresh();
    }, ms);
    return () => window.clearInterval(timer);
  }, [value, onRefresh, disabled]);

  const options: { value: AutoRefreshInterval; label: string }[] = [
    { value: 'off', label: t('k8sResources.autoRefresh.off', { defaultValue: 'Auto: Off' }) },
    { value: '5000', label: t('k8sResources.autoRefresh.s5', { defaultValue: 'Auto: 5s' }) },
    { value: '15000', label: t('k8sResources.autoRefresh.s15', { defaultValue: 'Auto: 15s' }) },
    { value: '30000', label: t('k8sResources.autoRefresh.s30', { defaultValue: 'Auto: 30s' }) },
  ];

  return (
    <div className={cn('inline-flex items-center gap-1.5', className)}>
      <Select value={value} onValueChange={(v) => onChange(v as AutoRefreshInterval)} disabled={disabled}>
        <SelectTrigger
          aria-label={t('k8sResources.autoRefresh.ariaLabel', { defaultValue: 'Auto refresh interval' })}
          className="w-auto min-w-[144px] gap-2 px-3 text-xs"
        >
          <div className="flex min-w-0 items-center gap-1.5 [&>span]:truncate">
            <Clock className={cn('h-3.5 w-3.5 shrink-0', value !== 'off' ? 'text-primary' : 'text-muted-foreground')} />
            <SelectValue />
          </div>
        </SelectTrigger>
        <SelectContent>
          {options.map((opt) => (
            <SelectItem key={opt.value} value={opt.value} className="text-xs">{opt.label}</SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

export function BatchActionBar({
  selectedCount, onClear, actions, children, className,
}: {
  selectedCount: number;
  onClear: () => void;
  actions?: ReactNode;
  children?: ReactNode;
  className?: string;
}) {
  const { t } = useTranslation();
  if (selectedCount <= 0) return null;
  return (
    <div className={cn('flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3.5 py-2 text-xs', className)}>
      <div className="flex items-center gap-2">
        <Badge variant="secondary" className="font-mono text-xs tabular-nums">
          {t('k8sResources.batch.selectedCount', { defaultValue: '{{count}} selected', count: selectedCount })}
        </Badge>
        <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground" onClick={onClear}>
          <X className="mr-1 h-3.5 w-3.5" />
          {t('k8sResources.batch.clearSelection', { defaultValue: 'Clear' })}
        </Button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {actions ?? children}
      </div>
    </div>
  );
}

export function EventsListPanel({
  events, loading, showInvolvedFilter,
}: {
  events: K8sEventItem[];
  loading: boolean;
  showInvolvedFilter?: boolean;
}) {
  const { t } = useTranslation();
  const [kindFilter, setKindFilter] = useState('all');

  const distinctKinds = useMemo(() => {
    const set = new Set<string>();
    events.forEach((ev) => {
      if (ev.involved_kind) set.add(ev.involved_kind);
    });
    return Array.from(set).sort();
  }, [events]);

  const effectiveKind = kindFilter !== 'all' && distinctKinds.includes(kindFilter) ? kindFilter : 'all';

  const filteredEvents = useMemo(
    () => (effectiveKind === 'all' ? events : events.filter((ev) => ev.involved_kind === effectiveKind)),
    [events, effectiveKind],
  );

  if (loading) return <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  if (events.length === 0) return <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('pods.emptyEventsTitle')}</div>;

  const displayFilter = showInvolvedFilter ?? distinctKinds.length > 1;

  return (
    <div className="space-y-2.5">
      {displayFilter && distinctKinds.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SelectFilter
            value={effectiveKind}
            onChange={setKindFilter}
            ariaLabel={t('pods.events.filterInvolvedKind', { defaultValue: 'Filter by resource kind' })}
            width="w-44"
            options={[
              { value: 'all', label: t('pods.events.allInvolvedKinds', { defaultValue: 'All Kinds' }) },
              ...distinctKinds.map((k) => ({ value: k, label: k })),
            ]}
          />
          <span className="text-xs text-muted-foreground tabular-nums">
            {filteredEvents.length} / {events.length}
          </span>
        </div>
      )}

      {filteredEvents.length === 0 ? (
        <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('pods.emptyEventsTitle')}</div>
      ) : (
        <div className="divide-y rounded-lg border">
          {filteredEvents.map((ev, idx) => (
            <div key={`${ev.namespace}:${ev.name}:${idx}`} className="space-y-1.5 p-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} />
                  <span className="font-mono font-semibold">{ev.reason}</span>
                  {(ev.involved_kind || ev.involved_name) && (
                    <Badge variant="outline" className="font-mono text-[10px] font-normal">
                      {ev.involved_kind}{ev.involved_name ? `/${ev.involved_name}` : ''}
                    </Badge>
                  )}
                  <span className="text-muted-foreground">×{ev.count}</span>
                </div>
                <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-muted-foreground">
                  {ev.first_seen && (
                    <span>{t('pods.eventColumns.firstSeen', { defaultValue: 'First' })}: {formatDateTime(ev.first_seen)}</span>
                  )}
                  <span>{t('pods.eventColumns.lastSeen', { defaultValue: 'Last' })}: {formatDateTime(ev.last_seen)}</span>
                </div>
              </div>
              <p className="leading-relaxed text-foreground/90">{ev.message}</p>
              {ev.source && <p className="font-mono text-[11px] text-muted-foreground">{ev.source}</p>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function OverflowPillList<T>({
  items, max = 2, empty = '—', title, popoverWidth = 'w-80', layout = 'wrap', singleLine = false,
  renderItem, renderPopoverItem,
}: {
  items: T[]; max?: number; empty?: string; title?: string; popoverWidth?: string; layout?: 'wrap' | 'col'; singleLine?: boolean;
  renderItem: (item: T, idx: number) => ReactNode;
  renderPopoverItem?: (item: T, idx: number) => ReactNode;
}) {
  if (items.length === 0) return <span className="text-xs text-muted-foreground">{empty}</span>;
  return (
    <div className={singleLine ? 'flex min-w-0 flex-nowrap items-center gap-1' : 'flex min-w-0 flex-wrap gap-1'}>
      {items.slice(0, max).map(renderItem)}
      {items.length > max && (
        <HoverCard openDelay={80} closeDelay={120}>
          <HoverCardTrigger asChild>
            <button
              type="button"
              className="inline-flex h-5 shrink-0 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              +{items.length - max}
            </button>
          </HoverCardTrigger>
          <HoverCardContent align="start" className={`${popoverWidth} space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]`}>
            {title && (
              <div className="flex items-center justify-between border-b pb-1.5">
                <span className="text-xs font-semibold text-foreground">{title} ({items.length})</span>
              </div>
            )}
            <div className={layout === 'col' ? 'flex max-h-64 flex-col gap-1.5 overflow-y-auto pr-0.5' : 'flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5'}>
              {items.map((item, idx) => (renderPopoverItem ?? renderItem)(item, idx))}
            </div>
          </HoverCardContent>
        </HoverCard>
      )}
    </div>
  );
}

export function SearchInput({
  value, onChange, placeholder, className = 'w-full sm:w-96',
}: { value: string; onChange: (v: string) => void; placeholder: string; className?: string }) {
  return (
    <div className={`relative ${className}`}>
      <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
      <Input value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} className="pl-9" />
    </div>
  );
}

export function SelectFilter({
  value, onChange, ariaLabel, options, width = 'w-40',
}: { value: string; onChange: (v: string) => void; ariaLabel: string; options: { value: string; label: string }[]; width?: string }) {
  return (
    <div className={width}>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger aria-label={ariaLabel}><SelectValue /></SelectTrigger>
        <SelectContent>
          {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  );
}

export function ClusterOnlySelector({
  clusters, selectedClusterId, onClusterChange, onRefresh, refreshing,
  ariaLabel, showCode = true, refreshLabel, triggerClassName, width = 'w-52',
}: {
  clusters: Cluster[]; selectedClusterId: string; onClusterChange: (id: string) => void;
  onRefresh: () => void; refreshing: boolean; ariaLabel: string;
  showCode?: boolean; refreshLabel: string; triggerClassName?: string; width?: string;
}) {
  const hasGlobalScopeBar = useHasGlobalScopeBar();
  return (
    <>
      {!hasGlobalScopeBar && (
        <div className={width}>
          <Select value={selectedClusterId} onValueChange={onClusterChange}>
            <SelectTrigger aria-label={ariaLabel} className={triggerClassName}>
              <SelectValue placeholder={ariaLabel} />
            </SelectTrigger>
            <SelectContent>
              {clusters.map((c) => (
                <SelectItem key={c.id} value={c.id}>{showCode ? `${c.name} (${c.code})` : c.name}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <Button variant="outline" size="sm" onClick={onRefresh} disabled={refreshing}>
        <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
        {refreshLabel}
      </Button>
    </>
  );
}

export type QuickActionTone = 'indigo' | 'sky' | 'cyan' | 'emerald' | 'violet' | 'amber' | 'orange';

const QUICK_ACTION_TONE_CLASSES: Record<QuickActionTone, string> = {
  indigo: 'border-indigo-500/35 bg-indigo-500/8 text-indigo-700 hover:bg-indigo-500/15 hover:text-indigo-800 dark:border-indigo-400/35 dark:bg-indigo-500/12 dark:text-indigo-300 dark:hover:bg-indigo-500/22',
  sky: 'border-sky-500/35 bg-sky-500/8 text-sky-700 hover:bg-sky-500/15 hover:text-sky-800 dark:border-sky-400/35 dark:bg-sky-500/12 dark:text-sky-300 dark:hover:bg-sky-500/22',
  cyan: 'border-cyan-500/35 bg-cyan-500/8 text-cyan-700 hover:bg-cyan-500/15 hover:text-cyan-800 dark:border-cyan-400/35 dark:bg-cyan-500/12 dark:text-cyan-300 dark:hover:bg-cyan-500/22',
  emerald: 'border-emerald-500/35 bg-emerald-500/8 text-emerald-700 hover:bg-emerald-500/15 hover:text-emerald-800 dark:border-emerald-400/35 dark:bg-emerald-500/12 dark:text-emerald-300 dark:hover:bg-emerald-500/22',
  violet: 'border-violet-500/35 bg-violet-500/8 text-violet-700 hover:bg-violet-500/15 hover:text-violet-800 dark:border-violet-400/35 dark:bg-violet-500/12 dark:text-violet-300 dark:hover:bg-violet-500/22',
  amber: 'border-amber-500/40 bg-amber-500/8 text-amber-700 hover:bg-amber-500/16 hover:text-amber-800 dark:border-amber-400/40 dark:bg-amber-500/12 dark:text-amber-300 dark:hover:bg-amber-500/22',
  orange: 'border-orange-500/40 bg-orange-500/8 text-orange-700 hover:bg-orange-500/16 hover:text-orange-800 dark:border-orange-400/40 dark:bg-orange-500/12 dark:text-orange-300 dark:hover:bg-orange-500/22',
};

export function QuickActionButton({
  tone, className, disabled, onClick, children,
}: {
  tone: QuickActionTone;
  className?: string;
  disabled?: boolean;
  onClick?: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={disabled}
      onClick={onClick}
      className={cn('h-7 text-xs font-medium shadow-none', QUICK_ACTION_TONE_CLASSES[tone], className)}
    >
      {children}
    </Button>
  );
}

export interface RowExtraAction {
  key: string;
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  onClick: () => void;
}

export function RowInspectDeleteActions({
  inspectLabel, deleteLabel, canWrite, onInspect, onDelete, onDiagnose,
  extraActions, inspectMenuLabel, deleteMenuLabel, compact,
}: {
  inspectLabel: string; deleteLabel: string; canWrite: boolean;
  onInspect: () => void; onDelete: () => void; onDiagnose?: () => void;
  extraActions?: RowExtraAction[];
  inspectMenuLabel?: string;
  deleteMenuLabel?: string;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const btnCls = compact ? 'h-7 w-7' : 'h-8 w-8';
  const iconCls = compact ? 'h-3.5 w-3.5' : 'h-4 w-4';
  const diagnoseLabel = t('ai.aiDiagnose');
  const extras = extraActions ?? [];
  const totalActions = 1 + (onDiagnose ? 1 : 0) + extras.length + (canWrite ? 1 : 0);

  if (totalActions > 2) {
    return (
      <ActionMenu ariaLabel={t('rbac.moreActions', { name: inspectLabel })} contentClassName="w-44">
        <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={onInspect}>
          {inspectMenuLabel ?? t('crds.actions.inspectYaml')}
        </ActionMenuItem>
        {onDiagnose && (
          <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={onDiagnose}>
            {diagnoseLabel}
          </ActionMenuItem>
        )}
        {extras.length > 0 && (
          <>
            <ActionMenuSeparator />
            {extras.map((action) => (
              <ActionMenuItem key={action.key} icon={action.icon} disabled={action.disabled} onClick={action.onClick}>
                {action.label}
              </ActionMenuItem>
            ))}
          </>
        )}
        {canWrite && (
          <>
            <ActionMenuSeparator />
            <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={onDelete}>
              {deleteMenuLabel ?? t('k8sResources.deleteDialog.confirm')}
            </ActionMenuItem>
          </>
        )}
      </ActionMenu>
    );
  }

  return (
    <div className="inline-flex items-center justify-end gap-1">
      <Button variant="ghost" size="icon" className={btnCls} aria-label={inspectLabel} title={compact ? 'YAML' : undefined} onClick={onInspect}>
        <Eye className={iconCls} />
      </Button>
      {onDiagnose && (
        <Button
          variant="ghost"
          size="icon"
          className={`${btnCls} text-indigo-600 hover:bg-indigo-500/10 hover:text-indigo-700 dark:text-indigo-400 dark:hover:text-indigo-300`}
          aria-label={`${diagnoseLabel} ${inspectLabel}`}
          title={diagnoseLabel}
          onClick={onDiagnose}
        >
          <Sparkles className={iconCls} />
        </Button>
      )}
      {extras.map((action) => (
        <Button
          key={action.key}
          type="button"
          variant="ghost"
          size="icon"
          className={btnCls}
          disabled={action.disabled}
          title={action.label}
          aria-label={action.label}
          onClick={action.onClick}
        >
          {action.icon}
        </Button>
      ))}
      {canWrite && (
        <Button
          variant="ghost" size="icon" className={`${btnCls} text-destructive hover:text-destructive`}
          aria-label={deleteLabel} title={compact ? deleteLabel : undefined} onClick={onDelete}
        >
          <Trash2 className={iconCls} />
        </Button>
      )}
    </div>
  );
}

export function ConfirmDeleteDialog({
  open, title, description, confirmLabel, busy, onClose, onConfirm,
}: {
  open: boolean; title: string; description: string; confirmLabel: string;
  busy: boolean; onClose: () => void; onConfirm: () => Promise<void> | void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o && !busy) onClose(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={onClose}>{t('common.actions.cancel')}</Button>
          <Button variant="destructive" disabled={busy} onClick={() => void onConfirm()}>{confirmLabel}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function YamlDetailSheet<D extends { yaml: string }>({
  open, loadKey, title, description, resourceLabel, canWrite, minHeight = 520,
  load, save, onDryRun, onDiagnose, renderSummary, renderBody, renderInspectActions, renderHeaderActions, successMessage, onOpenChange, onSaved,
}: {
  open: boolean; loadKey: string; title: ReactNode; description?: string; resourceLabel?: string;
  canWrite: boolean; minHeight?: number;
  load: () => Promise<D>; save: (yaml: string) => Promise<D>;
  onDryRun?: (yaml: string) => Promise<void | string>;
  onDiagnose?: () => void;
  renderSummary?: (detail: D) => ReactNode;
  renderBody?: (detail: D, yamlEditor: ReactNode) => ReactNode;
  renderInspectActions?: (detail: D | null, helpers: { loading: boolean; reload: () => void }) => ReactNode;
  renderHeaderActions?: (detail: D | null, helpers: { loading: boolean; reload: () => void }) => ReactNode;
  successMessage?: string;
  onOpenChange: (open: boolean) => void; onSaved?: () => void;
}) {
  const { t } = useTranslation();
  useCloseOnAiOpen(open, () => onOpenChange(false));
  const [detail, setDetail] = useState<D | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadTick, setReloadTick] = useState(0);
  const prevLoadKeyRef = useRef('');

  const reload = useCallback(() => {
    setReloadTick((v) => v + 1);
  }, []);

  useEffect(() => {
    let active = true;
    if (!open || !loadKey) {
      prevLoadKeyRef.current = '';
      queueMicrotask(() => { if (active) { setDetail(null); setLoadError(null); setLoading(false); } });
      return () => { active = false; };
    }
    const isKeyChanged = prevLoadKeyRef.current !== loadKey;
    prevLoadKeyRef.current = loadKey;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setLoadError(null);
      if (isKeyChanged) setDetail(null);
      load()
        .then((res) => { if (active) setDetail(res); })
        .catch((err) => {
          if (!active) return;
          const msg = err instanceof Error ? err.message : t('common.error');
          setDetail(null);
          setLoadError(msg);
          toast.error(msg);
        })
        .finally(() => { if (active) setLoading(false); });
    });
    return () => { active = false; };
  }, [open, loadKey, reloadTick]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-3xl">
        <SheetHeader className="space-y-2 pr-8">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">{title}</SheetTitle>
            {loadKey && (
              <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={reload}>
                <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
                {t('common.refresh')}
              </Button>
            )}
          </div>
          <SheetDescription className={description ? 'font-mono text-xs' : 'sr-only'}>
            {description || 'YAML'}
          </SheetDescription>
          {(renderInspectActions || onDiagnose || renderHeaderActions) && (
            <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
              {renderInspectActions?.(detail, { loading, reload })}
              {onDiagnose && (
                <QuickActionButton tone="indigo" onClick={onDiagnose}>
                  <Sparkles className="mr-1.5 h-3.5 w-3.5" />
                  {t('ai.aiDiagnose')}
                </QuickActionButton>
              )}
              {renderHeaderActions?.(detail, { loading, reload })}
            </div>
          )}
        </SheetHeader>
        {loading && !detail ? (
          <div className="py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
        ) : loadError || !detail ? (
          <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError || t('common.error')}</div>
        ) : (() => {
          const yamlEditor = (
            <YamlEditorWithDiff
              key={`${loadKey}:${reloadTick}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={resourceLabel}
              minHeight={minHeight}
              onDryRun={onDryRun}
              onSave={async (nextYaml) => {
                try {
                  const updated = await save(nextYaml);
                  setDetail(updated);
                  if (successMessage) toast.success(successMessage);
                  onSaved?.();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                  throw err;
                }
              }}
            />
          );
          if (renderBody) {
            return <div className="mt-4">{renderBody(detail, yamlEditor)}</div>;
          }
          if (renderSummary) {
            return (
              <Tabs key={loadKey} defaultValue="summary" className="mt-4 space-y-3">
                <TabsList>
                  <TabsTrigger value="summary">{t('k8sResources.detail.tabInfo')}</TabsTrigger>
                  <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
                </TabsList>
                <TabsContent value="summary" className="space-y-4">
                  {renderSummary(detail)}
                </TabsContent>
                <TabsContent value="yaml">
                  {yamlEditor}
                </TabsContent>
              </Tabs>
            );
          }
          return <div className="mt-4">{yamlEditor}</div>;
        })()}
      </SheetContent>
    </Sheet>
  );
}

export function TopologyDialog({
  open, clusterId, namespace, titleSuffix, kind, workloadName, podName, customObject,
  customLoader, customLoaderKey, layerLabels, showEdgeLabelsAlways, onInspectCustomNode,
  onClose, onInspectPod, children,
}: {
  open: boolean; clusterId: string; namespace?: string; titleSuffix: string;
  kind?: WorkloadKind; workloadName?: string; podName?: string;
  customObject?: { crdName: string; version?: string; objectName: string };
  customLoader?: () => Promise<import('@/api/modules/k8sResources').WorkloadTopology>;
  customLoaderKey?: string;
  layerLabels?: Record<number, string>;
  showEdgeLabelsAlways?: boolean;
  onInspectCustomNode?: (node: import('@/api/modules/k8sResources').TopologyNode) => boolean;
  onClose: () => void; onInspectPod?: (podName: string, podNs?: string) => void;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  useCloseOnAiOpen(open, onClose);
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) onClose(); }}>
      <DialogContent className="w-[95vw] max-w-7xl overflow-hidden sm:max-w-7xl">
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2 font-mono">
            <Network className="h-4 w-4 text-primary" />
            <span>{t('workloads.detail.tabTopology')} · {titleSuffix}</span>
            {namespace && <Badge variant="secondary" className="font-mono text-xs font-normal">{namespace}</Badge>}
          </DialogTitle>
          <DialogDescription className="sr-only">{t('workloads.detail.tabTopology')}</DialogDescription>
        </DialogHeader>
        {open && clusterId && (
          <WorkloadTopologyGraph
            clusterId={clusterId}
            namespace={namespace || ''}
            kind={kind}
            workloadName={workloadName}
            podName={podName}
            customObject={customObject}
            customLoader={customLoader}
            customLoaderKey={customLoaderKey}
            layerLabels={layerLabels}
            showEdgeLabelsAlways={showEdgeLabelsAlways}
            onInspectCustomNode={onInspectCustomNode}
            onInspectPod={onInspectPod}
          />
        )}
        {children}
      </DialogContent>
    </Dialog>
  );
}

function tryFormatAnnotationJson(raw: string): string {
  const trimmed = raw.trim();
  if ((!trimmed.startsWith('{') && !trimmed.startsWith('[')) || trimmed.length < 2) {
    return raw;
  }
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return raw;
  }
}

export function K8sLabelsSection({
  title,
  map,
  isProtectedKey,
}: {
  title: string;
  map?: Record<string, string>;
  isProtectedKey?: (key: string) => boolean;
}) {
  const entries = Object.entries(map ?? {}).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      <div className="flex flex-wrap gap-1.5">
        {entries.length === 0 ? (
          <span className="text-xs text-muted-foreground">—</span>
        ) : (
          entries.map(([k, v]) => (
            <span
              key={k}
              className="inline-flex max-w-full items-center gap-1 break-all rounded-md bg-secondary px-2 py-0.5 font-mono text-[11px] leading-snug text-secondary-foreground"
            >
              {isProtectedKey?.(k) && <Lock className="h-2.5 w-2.5 shrink-0 text-amber-500" />}
              <span>{k}={v}</span>
            </span>
          ))
        )}
      </div>
    </div>
  );
}

export function K8sAnnotationsSection({
  title,
  map,
  canEdit,
  onSaveAnnotations,
}: {
  title: string;
  map?: Record<string, string>;
  canEdit?: boolean;
  onSaveAnnotations?: (next: Record<string, string>) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [expandedKeys, setExpandedKeys] = useState<Record<string, boolean>>({});
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [rows, setRows] = useState<Array<{ key: string; value: string }>>([]);
  const [saving, setSaving] = useState(false);
  const entries = Object.entries(map ?? {}).sort(([a], [b]) => a.localeCompare(b));

  const toggleExpand = (key: string) => {
    setExpandedKeys((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const handleCopy = async (key: string, value: string) => {
    await navigator.clipboard.writeText(value);
    setCopiedKey(key);
    toast.success(t('nodes.detail.valueCopied'));
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1500);
  };

  const startEdit = () => {
    setRows(entries.map(([key, value]) => ({ key, value })));
    setEditing(true);
  };

  const handleSave = async () => {
    if (!onSaveAnnotations) return;
    setSaving(true);
    try {
      const next: Record<string, string> = {};
      rows.forEach((r) => {
        if (r.key.trim()) next[r.key.trim()] = r.value;
      });
      await onSaveAnnotations(next);
      setEditing(false);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
        {canEdit && onSaveAnnotations && !editing && (
          <Button type="button" variant="outline" size="sm" className="h-6 px-2 text-[11px]" onClick={startEdit}>
            <Pencil className="mr-1 h-3 w-3" />
            {t('nodes.detail.editAnnotations', { defaultValue: 'Edit Annotations' })}
          </Button>
        )}
      </div>
      {editing ? (
        <div className="space-y-2 rounded-lg border p-3">
          <div className="max-h-56 space-y-2 overflow-y-auto pr-1">
            {rows.map((row, idx) => (
              <div key={idx} className="grid grid-cols-12 items-center gap-2">
                <Input
                  value={row.key}
                  onChange={(e) => setRows((p) => p.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                  placeholder="Key"
                  className="col-span-5 font-mono text-xs"
                />
                <Input
                  value={row.value}
                  onChange={(e) => setRows((p) => p.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                  placeholder="Value"
                  className="col-span-6 font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="col-span-1 h-8 w-8 text-destructive"
                  onClick={() => setRows((p) => p.filter((_, i) => i !== idx))}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => setRows((p) => [...p, { key: '', value: '' }])}>
              <Plus className="mr-1 h-3.5 w-3.5" />{t('nodes.metaDialog.addAnnotation', { defaultValue: 'Add Annotation' })}
            </Button>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" size="sm" className="h-7 text-xs" disabled={saving} onClick={() => setEditing(false)}>
                {t('common.actions.cancel')}
              </Button>
              <Button type="button" size="sm" className="h-7 text-xs" disabled={saving} onClick={() => void handleSave()}>
                {t('common.actions.saveChanges')}
              </Button>
            </div>
          </div>
        </div>
      ) : entries.length === 0 ? (
        <span className="text-xs text-muted-foreground">—</span>
      ) : (
        <div className="divide-y rounded-lg border">
          {entries.map(([k, v]) => {
            const isLong = v.length > 140 || v.includes('\n');
            const expanded = Boolean(expandedKeys[k]);
            const displayValue = expanded ? tryFormatAnnotationJson(v) : v;
            return (
              <div key={k} className="space-y-1.5 px-3 py-2 text-xs">
                <div className="flex items-start justify-between gap-2">
                  <span className="break-all font-mono text-[11px] font-medium text-foreground">{k}</span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {isLong && (
                      <button
                        type="button"
                        className="text-[11px] font-medium text-primary hover:underline"
                        onClick={() => toggleExpand(k)}
                      >
                        {expanded ? t('nodes.detail.collapse') : t('nodes.detail.expand')}
                      </button>
                    )}
                    <button
                      type="button"
                      title={t('nodes.detail.copyValue')}
                      aria-label={t('nodes.detail.copyValue')}
                      className="rounded p-0.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                      onClick={() => void handleCopy(k, v)}
                    >
                      {copiedKey === k ? <Check className="h-3.5 w-3.5 text-emerald-500" /> : <Copy className="h-3.5 w-3.5" />}
                    </button>
                  </div>
                </div>
                <div
                  className={cn(
                    'break-all whitespace-pre-wrap rounded bg-muted/40 px-2 py-1 font-mono text-[11px] leading-relaxed text-muted-foreground',
                    isLong && !expanded && 'line-clamp-2',
                  )}
                >
                  {displayValue || '—'}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export type K8sMetricTone = 'primary' | 'success' | 'danger' | 'warning' | 'violet' | 'neutral';

export interface K8sMetricItem {
  key: string;
  label: string;
  value: ReactNode;
  icon: ReactNode;
  tone?: K8sMetricTone;
  badge?: ReactNode;
  subtext?: ReactNode;
  active?: boolean;
  onClick?: () => void;
}

const METRIC_ICON_TONE: Record<K8sMetricTone, string> = {
  primary: 'bg-primary/10 text-primary',
  success: 'bg-status-success-subtle text-status-success',
  danger: 'bg-status-danger-subtle text-status-danger',
  warning: 'bg-status-warning-subtle text-status-warning',
  violet: 'bg-violet-500/10 text-violet-600 dark:text-violet-400',
  neutral: 'bg-muted text-muted-foreground',
};

const METRIC_BADGE_TONE: Record<K8sMetricTone, string> = {
  primary: 'border-primary/25 bg-primary/8 text-primary',
  success: 'border-status-success-border/80 bg-status-success-subtle text-status-success',
  danger: 'border-status-danger-border/80 bg-status-danger-subtle text-status-danger',
  warning: 'border-status-warning-border/80 bg-status-warning-subtle text-status-warning',
  violet: 'border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-500/30 dark:bg-violet-500/15 dark:text-violet-300',
  neutral: 'border-border/80 bg-muted text-muted-foreground',
};

/** 紧凑单行 4 列 KPI 概览条（节省垂直空间，更多表格行首屏可见） */
export function K8sMetricStrip({ items, className }: { items: K8sMetricItem[]; className?: string }) {
  return (
    <div className={cn('grid grid-cols-2 gap-3 lg:grid-cols-4', className)}>
      {items.map((item) => {
        const tone = item.tone ?? 'neutral';
        const inner = (
          <div className="flex items-center justify-between gap-2.5">
            <div className="flex min-w-0 items-center gap-2.5">
              <span className={cn('inline-flex size-7 shrink-0 items-center justify-center rounded-lg', METRIC_ICON_TONE[tone])}>
                {item.icon}
              </span>
              <div className="min-w-0">
                <div className="truncate text-[11px] font-medium text-muted-foreground">{item.label}</div>
                <div className="flex min-w-0 items-baseline gap-1">
                  <span className={cn(
                    'font-mono text-lg font-semibold leading-tight tracking-tight tabular-nums',
                    tone === 'danger' ? 'text-status-danger' : 'text-foreground',
                  )}>
                    {item.value}
                  </span>
                  {item.subtext && (
                    <span className="truncate text-[11px] text-muted-foreground">{item.subtext}</span>
                  )}
                </div>
              </div>
            </div>
            {item.badge && (
              <span className={cn(
                'inline-flex shrink-0 items-center rounded-md border px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap',
                METRIC_BADGE_TONE[tone],
              )}>
                {item.badge}
              </span>
            )}
          </div>
        );
        const cardCls = cn(
          'rounded-xl border border-border bg-card px-3.5 py-2.5 text-left shadow-[var(--ui-shadow-card)] transition-colors',
          item.onClick && 'cursor-pointer hover:border-foreground/25 focus-visible:outline-none focus-visible:bg-accent/40',
          item.active && 'border-foreground/40 ring-1 ring-foreground/10',
        );
        if (item.onClick) {
          return (
            <button key={item.key} type="button" onClick={item.onClick} className={cardCls}>
              {inner}
            </button>
          );
        }
        return (
          <div key={item.key} className={cardCls}>
            {inner}
          </div>
        );
      })}
    </div>
  );
}

/** 凹槽分段状态筛选胶囊（Cloud Mist 表格工具栏风格） */
export function SegmentedStatusFilter({
  value,
  onChange,
  options,
  ariaLabel,
  className,
}: {
  value: string;
  onChange: (value: string) => void;
  options: { value: string; label: string; count?: number }[];
  ariaLabel: string;
  className?: string;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={cn(
        'inline-flex flex-wrap items-center gap-0.5 rounded-lg border border-border/75 bg-[hsl(var(--ui-segment-bg))] p-0.5',
        className,
      )}
    >
      {options.map((opt) => {
        const active = value === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(opt.value)}
            className={cn(
              'inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs whitespace-nowrap transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
              active
                ? 'bg-card font-semibold text-primary shadow-[0_1px_2px_rgb(15_23_42/0.07)]'
                : 'font-medium text-muted-foreground hover:text-foreground',
            )}
          >
            <span>{opt.label}</span>
            {opt.count !== undefined && (
              <span className={cn('font-mono text-[11px] tabular-nums', active ? 'text-primary/80' : 'text-muted-foreground/75')}>
                {opt.count}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
