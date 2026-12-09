import { useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, Network, RefreshCw, Search, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import type { Cluster } from '@/api/modules/clusters';
import { YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import type { WorkloadKind } from '@/api/modules/k8sResources';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { CardContent } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/empty-state';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

export interface K8sColumn<T> {
  header: ReactNode;
  headClassName?: string;
  cellClassName?: string;
  render: (item: T) => ReactNode;
}

export function K8sDataTable<T>({
  columns, items, rowKey, loading, emptyIcon, emptyTitle, emptyDescription,
  minWidth = 'min-w-[1000px] table-fixed', dimOnLoading, roundedBorder,
}: {
  columns: K8sColumn<T>[]; items: T[]; rowKey: (item: T) => string; loading: boolean;
  emptyIcon: ReactNode; emptyTitle: string; emptyDescription: string;
  minWidth?: string; dimOnLoading?: boolean; roundedBorder?: boolean;
}) {
  const { t } = useTranslation();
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
          <TableRow className={roundedBorder ? undefined : 'bg-muted/25'}>
            {columns.map((c, i) => <TableHead key={i} className={c.headClassName}>{c.header}</TableHead>)}
          </TableRow>
        </TableHeader>
        <TableBody className={dimOnLoading ? (loading ? 'opacity-60 transition-opacity' : 'transition-opacity') : undefined}>
          {loading && items.length === 0 ? (
            <TableRow>
              <TableCell colSpan={columns.length} className="h-24 text-center text-muted-foreground">
                {t('rbac.loading')}
              </TableCell>
            </TableRow>
          ) : (
            items.map((item) => (
              <TableRow key={rowKey(item)}>
                {columns.map((c, i) => <TableCell key={i} className={c.cellClassName}>{c.render(item)}</TableCell>)}
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  );
}

export function OverflowPillList<T>({
  items, max = 2, empty = '—', title, popoverWidth = 'w-80', layout = 'wrap',
  renderItem, renderPopoverItem,
}: {
  items: T[]; max?: number; empty?: string; title?: string; popoverWidth?: string; layout?: 'wrap' | 'col';
  renderItem: (item: T, idx: number) => ReactNode;
  renderPopoverItem?: (item: T, idx: number) => ReactNode;
}) {
  if (items.length === 0) return <span className="text-xs text-muted-foreground">{empty}</span>;
  return (
    <div className="flex min-w-0 flex-wrap gap-1">
      {items.slice(0, max).map(renderItem)}
      {items.length > max && (
        <HoverCard openDelay={80} closeDelay={120}>
          <HoverCardTrigger asChild>
            <button
              type="button"
              className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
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
  value, onChange, placeholder, className = 'w-full sm:w-80',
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
  return (
    <>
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
      <Button variant="outline" size="sm" onClick={onRefresh} disabled={refreshing}>
        <RefreshCw className={`mr-1.5 h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />
        {refreshLabel}
      </Button>
    </>
  );
}

export function RowInspectDeleteActions({
  inspectLabel, deleteLabel, canWrite, onInspect, onDelete, compact,
}: {
  inspectLabel: string; deleteLabel: string; canWrite: boolean;
  onInspect: () => void; onDelete: () => void; compact?: boolean;
}) {
  const btnCls = compact ? 'h-7 w-7' : 'h-8 w-8';
  const iconCls = compact ? 'h-3.5 w-3.5' : 'h-4 w-4';
  return (
    <div className="inline-flex items-center justify-end gap-1">
      <Button variant="ghost" size="icon" className={btnCls} aria-label={inspectLabel} title={compact ? 'YAML' : undefined} onClick={onInspect}>
        <Eye className={iconCls} />
      </Button>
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
  load, save, renderSummary, successMessage, onOpenChange, onSaved,
}: {
  open: boolean; loadKey: string; title: ReactNode; description?: string; resourceLabel?: string;
  canWrite: boolean; minHeight?: number;
  load: () => Promise<D>; save: (yaml: string) => Promise<D>;
  renderSummary?: (detail: D) => ReactNode; successMessage?: string;
  onOpenChange: (open: boolean) => void; onSaved?: () => void;
}) {
  const { t } = useTranslation();
  const [detail, setDetail] = useState<D | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    if (!open || !loadKey) {
      queueMicrotask(() => { if (active) { setDetail(null); setLoadError(null); setLoading(false); } });
      return () => { active = false; };
    }
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setLoadError(null);
      setDetail(null);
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
  }, [open, loadKey]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        <SheetHeader>
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">{title}</SheetTitle>
          <SheetDescription className={description ? 'font-mono text-xs' : 'sr-only'}>
            {description || 'YAML'}
          </SheetDescription>
        </SheetHeader>
        {loading || (!detail && !loadError) ? (
          <div className="py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
        ) : loadError || !detail ? (
          <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError || t('common.error')}</div>
        ) : (
          <div className="mt-4 space-y-4">
            {renderSummary?.(detail)}
            <YamlEditorWithDiff
              key={`${loadKey}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={resourceLabel}
              minHeight={minHeight}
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
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

export function TopologyDialog({
  open, clusterId, namespace, titleSuffix, kind, workloadName, podName, customObject,
  onClose, onInspectPod,
}: {
  open: boolean; clusterId: string; namespace?: string; titleSuffix: string;
  kind?: WorkloadKind; workloadName?: string; podName?: string;
  customObject?: { crdName: string; version?: string; objectName: string };
  onClose: () => void; onInspectPod: (podName: string, podNs?: string) => void;
}) {
  const { t } = useTranslation();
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
            onInspectPod={onInspectPod}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
