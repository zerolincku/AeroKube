import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Cpu, HardDrive, Layers, MemoryStick, Network, Puzzle } from 'lucide-react';
import type { ExtendedResourceCategory } from '@/api/modules/resourceCatalog';
import type { PodNetworkInfo } from '@/api/modules/k8s/types';
import {
  buildExtendedAllocations,
  categoryLabelKey,
  COLOR_TONE_STYLES,
  EXTENDED_RESOURCE_CATEGORIES,
  resolveExtendedResource,
  type ExtendedResourceAllocationItem,
} from '@/lib/extended-resources';
import { formatExtendedQuantity, isSmallDiscreteCount } from '@/lib/k8s-quantity';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { cn } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

export function CategoryIcon({ category, className }: { category: ExtendedResourceCategory; className?: string }) {
  switch (category) {
    case 'accelerator':
      return <Cpu className={className} />;
    case 'network':
      return <Network className={className} />;
    case 'memory':
      return <MemoryStick className={className} />;
    case 'storage':
      return <HardDrive className={className} />;
    default:
      return <Puzzle className={className} />;
  }
}

/**
 * Renders a single extended resource allocation using either discrete Slot Blocks (for whole GPUs/RDMA <= 16)
 * or a color-coded Progress Bar (for MiB/Bytes/IP pools/large counts), with a rich hover breakdown Tooltip.
 */
export function ExtendedResourceSlotBar({
  item,
  compact = false,
}: {
  item: ExtendedResourceAllocationItem;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const { definition, displayName, hardwareModel } = item.resolved;
  const tone = COLOR_TONE_STYLES[definition.color_tone] ?? COLOR_TONE_STYLES.slate;
  const slotInfo = isSmallDiscreteCount(item.allocatable, 16);
  const useSlots = definition.display_mode === 'slot' && slotInfo.discrete;
  const filledSlots = useSlots ? Math.min(slotInfo.total, Math.max(0, Math.round(item.requestedNum))) : 0;
  const isSaturated = item.allocatableNum > 0 && item.requestedNum >= item.allocatableNum;
  const isHigh = !isSaturated && item.percent >= 80;

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip>
        <TooltipTrigger asChild>
          <div className={cn('cursor-help rounded border bg-card/60 transition-colors hover:border-primary/40', compact ? 'p-2' : 'p-2.5')}>
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className={cn('inline-flex size-5 shrink-0 items-center justify-center rounded', tone.iconBg)}>
                    <CategoryIcon category={definition.category} className="size-3" />
                  </span>
                  <span className="truncate text-xs font-medium text-foreground">{displayName}</span>
                  {hardwareModel && (
                    <Badge variant="secondary" className="h-4 max-w-[160px] truncate px-1.5 font-mono text-[10px] font-normal">
                      {hardwareModel}
                    </Badge>
                  )}
                </div>
                {!compact && (
                  <div className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">{item.key}</div>
                )}
              </div>
              <div className="shrink-0 text-right font-mono text-xs tabular-nums">
                <span className={cn('font-semibold', isSaturated && 'text-rose-600 dark:text-rose-400', isHigh && 'text-amber-600 dark:text-amber-400')}>
                  {item.requestedFormatted}
                </span>
                <span className="text-muted-foreground"> / {item.allocatableFormatted}</span>
                {definition.unit && definition.value_format === 'count' && !item.allocatableFormatted.includes(definition.unit) && (
                  <span className="ml-1 text-[10px] text-muted-foreground">{definition.unit}</span>
                )}
              </div>
            </div>

            {useSlots ? (
              <div className="mt-2 flex items-center gap-2">
                <div className="flex flex-1 flex-wrap gap-1" aria-label={`${filledSlots}/${slotInfo.total}`}>
                  {Array.from({ length: slotInfo.total }).map((_, idx) => (
                    <span
                      key={idx}
                      className={cn(
                        'h-2.5 flex-1 min-w-[10px] max-w-[26px] rounded-[2px] transition-colors',
                        idx < filledSlots
                          ? (isSaturated ? 'bg-rose-500 dark:bg-rose-400' : tone.slotFilled)
                          : tone.slotEmpty,
                      )}
                    />
                  ))}
                </div>
                <span className="w-9 shrink-0 text-right font-mono text-[10px] text-muted-foreground tabular-nums">
                  {item.percent}%
                </span>
              </div>
            ) : (
              <div className="mt-2 flex items-center gap-2">
                <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                  <div
                    className={cn(
                      'h-full rounded-full transition-all',
                      isSaturated ? 'bg-rose-500' : isHigh ? 'bg-amber-500' : tone.bar,
                    )}
                    style={{ width: `${Math.min(100, Math.max(0, item.percent))}%` }}
                  />
                </div>
                <span className="w-9 shrink-0 text-right font-mono text-[10px] text-muted-foreground tabular-nums">
                  {item.percent}%
                </span>
              </div>
            )}
          </div>
        </TooltipTrigger>
        <TooltipContent side="top" align="start" className="w-64 space-y-1.5 p-3 text-xs">
          <div className="font-semibold">{displayName}</div>
          <div className="font-mono text-[10px] opacity-75">{item.key}</div>
          <div className="space-y-1 border-t border-background/20 pt-1.5 font-mono text-[11px]">
            <div className="flex justify-between gap-3">
              <span className="opacity-80">{t('metrics.tooltip.requested')}</span>
              <span className="font-semibold">{item.requestedFormatted} ({item.percent}%)</span>
            </div>
            <div className="flex justify-between gap-3">
              <span className="opacity-80">{t('metrics.tooltip.allocatable')}</span>
              <span>{item.allocatableFormatted}</span>
            </div>
            <div className="flex justify-between gap-3">
              <span className="opacity-80">{t('metrics.tooltip.capacity')}</span>
              <span>{item.capacityFormatted}</span>
            </div>
            {useSlots && (
              <div className="flex justify-between gap-3">
                <span className="opacity-80">{t('nodes.podDensity.available')}</span>
                <span>{Math.max(0, slotInfo.total - filledSlots)}</span>
              </div>
            )}
            {hardwareModel && (
              <div className="flex justify-between gap-3">
                <span className="opacity-80">{t('resourceCatalog.modelLabel', { defaultValue: 'Hardware' })}</span>
                <span className="truncate">{hardwareModel}</span>
              </div>
            )}
          </div>
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

/**
 * Grouped extended resource allocation matrix for NodeDetailSheet and ClusterDetailPage.
 */
export function ExtendedResourceMatrix({
  capacity,
  allocatable,
  requested,
  nodeLabels,
  includeEphemeralStorage,
  title,
  compact = false,
}: {
  capacity?: Record<string, string>;
  allocatable?: Record<string, string>;
  requested?: Record<string, string>;
  nodeLabels?: Record<string, string>;
  includeEphemeralStorage?: { allocatableBytes: number; capacityBytes: number; requestedBytes?: number };
  title?: string;
  compact?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const catalog = useResourceCatalog();

  const grouped = useMemo(() => {
    const items = buildExtendedAllocations(
      { capacity, allocatable, requested, nodeLabels, includeEphemeralStorage },
      catalog,
      i18n.language,
    );
    const groups: Array<{ category: ExtendedResourceCategory; items: ExtendedResourceAllocationItem[] }> = [];
    for (const cat of EXTENDED_RESOURCE_CATEGORIES) {
      const catItems = items.filter((it) => it.resolved.definition.category === cat);
      if (catItems.length > 0) groups.push({ category: cat, items: catItems });
    }
    return groups;
  }, [capacity, allocatable, requested, nodeLabels, includeEphemeralStorage, catalog, i18n.language]);

  if (grouped.length === 0) return null;

  return (
    <div className="space-y-3">
      {title && <div className="text-xs font-medium text-muted-foreground">{title}</div>}
      <div className="space-y-3">
        {grouped.map((g) => (
          <div key={g.category} className="space-y-1.5">
            <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
              <CategoryIcon category={g.category} className="size-3.5" />
              <span>{t(categoryLabelKey(g.category), { defaultValue: g.category })}</span>
              <span className="font-mono font-normal opacity-75">({g.items.length})</span>
            </div>
            <div className={cn('grid gap-2', compact ? 'sm:grid-cols-2' : 'sm:grid-cols-2')}>
              {g.items.map((item) => (
                <ExtendedResourceSlotBar key={item.key} item={item} compact={compact} />
              ))}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

/**
 * Adaptive top summary strip for NodeListPage & ClusterDetailPage.
 * Hidden automatically when the cluster has no extended resources.
 * When `onSelectKey` is provided, clicking a chip filters nodes possessing that resource.
 */
export function ExtendedResourceSummaryStrip({
  items,
  activeKey,
  onSelectKey,
}: {
  items: Array<ExtendedResourceAllocationItem & { nodeCount?: number }>;
  activeKey?: string;
  onSelectKey?: (key: string) => void;
}) {
  const { t } = useTranslation();
  if (items.length === 0) return null;

  return (
    <div className="rounded-lg border bg-card/50 p-3">
      <div className="mb-2 flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
          <Layers className="size-3.5" />
          <span>{t('resourceCatalog.summaryStripTitle', { defaultValue: 'Extended & Accelerator Resources' })}</span>
          <Badge variant="secondary" className="h-4 px-1.5 font-mono text-[10px]">{items.length}</Badge>
        </div>
        {onSelectKey && activeKey && (
          <button
            type="button"
            onClick={() => onSelectKey('')}
            className="text-[11px] text-primary hover:underline"
          >
            {t('resourceCatalog.clearFilter', { defaultValue: 'Clear resource filter' })}
          </button>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        {items.map((item) => {
          const { definition, displayName } = item.resolved;
          const tone = COLOR_TONE_STYLES[definition.color_tone] ?? COLOR_TONE_STYLES.slate;
          const selected = activeKey === item.key;
          const isSaturated = item.allocatableNum > 0 && item.requestedNum >= item.allocatableNum;
          const content = (
            <>
              <span className={cn('inline-flex size-5 shrink-0 items-center justify-center rounded', tone.iconBg)}>
                <CategoryIcon category={definition.category} className="size-3" />
              </span>
              <span className="font-medium text-foreground">{item.resolved.shortName}</span>
              <span className={cn('font-mono tabular-nums', isSaturated ? 'font-semibold text-rose-600 dark:text-rose-400' : 'text-muted-foreground')}>
                {item.requestedFormatted}/{item.allocatableFormatted}
              </span>
              <span className="font-mono text-[10px] text-muted-foreground tabular-nums">({item.percent}%)</span>
              {item.nodeCount !== undefined && (
                <span className="text-[10px] text-muted-foreground">· {item.nodeCount}N</span>
              )}
            </>
          );

          const cls = cn(
            'inline-flex items-center gap-1.5 rounded border px-2.5 py-1 text-xs transition-colors',
            selected
              ? 'border-primary bg-primary/10 ring-1 ring-primary/30'
              : 'bg-background hover:border-primary/40',
          );

          return (
            <TooltipProvider key={item.key} delayDuration={150}>
              <Tooltip>
                <TooltipTrigger asChild>
                  {onSelectKey ? (
                    <button
                      type="button"
                      className={cls}
                      onClick={() => onSelectKey(selected ? '' : item.key)}
                    >
                      {content}
                    </button>
                  ) : (
                    <div className={cn(cls, 'cursor-help')}>{content}</div>
                  )}
                </TooltipTrigger>
                <TooltipContent side="top" className="space-y-1 text-xs">
                  <div className="font-semibold">{displayName}</div>
                  <div className="font-mono text-[10px] opacity-80">{item.key}</div>
                  <div className="font-mono text-[11px]">
                    Req {item.requestedFormatted} / Alloc {item.allocatableFormatted} (Cap {item.capacityFormatted})
                  </div>
                  {onSelectKey && (
                    <div className="text-[10px] opacity-75">
                      {t('resourceCatalog.clickToFilterNodes', { defaultValue: 'Click to filter nodes with this resource' })}
                    </div>
                  )}
                </TooltipContent>
              </Tooltip>
            </TooltipProvider>
          );
        })}
      </div>
    </div>
  );
}

/**
 * Compact table cell renderer for NodeListPage (non-colliding short names + saturation colors + rich tooltip)
 * and Pod lists (showing what extended resources a Pod holds).
 */
export function ExtendedResourceCompactCell({
  allocatable,
  requested,
  capacity,
  nodeLabels,
  volumesAttached,
  volumesInUse,
  maxVisible = 3,
  singleLine = false,
}: {
  allocatable?: Record<string, string>;
  requested?: Record<string, string>;
  capacity?: Record<string, string>;
  nodeLabels?: Record<string, string>;
  volumesAttached?: number;
  volumesInUse?: number;
  maxVisible?: number;
  singleLine?: boolean;
}) {
  const { i18n } = useTranslation();
  const catalog = useResourceCatalog();

  const items = useMemo(
    () => buildExtendedAllocations({ capacity, allocatable, requested, nodeLabels }, catalog, i18n.language),
    [capacity, allocatable, requested, nodeLabels, catalog, i18n.language],
  );

  const hasVolumes = (volumesAttached ?? 0) > 0 || (volumesInUse ?? 0) > 0;
  if (items.length === 0 && !hasVolumes) {
    return <span className="text-xs text-muted-foreground">—</span>;
  }

  const effectiveMax = singleLine ? Math.min(maxVisible, 1) : maxVisible;
  const visible = items.slice(0, effectiveMax);
  const hidden = items.slice(effectiveMax);

  return (
    <div className={cn(singleLine ? 'space-y-0.5' : 'space-y-1')}>
      {visible.length > 0 && (
        <div className={cn('flex items-center gap-1', singleLine ? 'flex-nowrap overflow-hidden' : 'flex-wrap')}>
          {visible.map((item) => {
            const { definition, displayName, shortName, hardwareModel } = item.resolved;
            const tone = COLOR_TONE_STYLES[definition.color_tone] ?? COLOR_TONE_STYLES.slate;
            const hasCapacity = Boolean(allocatable && Object.keys(allocatable).length > 0);
            const isSaturated = hasCapacity && item.allocatableNum > 0 && item.requestedNum >= item.allocatableNum;
            const label = hasCapacity
              ? `${shortName}: ${item.requestedFormatted}/${item.allocatableFormatted}`
              : `${shortName}: ${item.requestedFormatted}`;

            return (
              <TooltipProvider key={item.key} delayDuration={150}>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Badge
                      variant="outline"
                      className={cn(
                        'h-5 max-w-full cursor-help gap-1 truncate px-1.5 font-mono text-[10px] font-medium tabular-nums',
                        isSaturated
                          ? 'border-rose-300 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300'
                          : tone.badge,
                      )}
                    >
                      <CategoryIcon category={definition.category} className="size-2.5 shrink-0" />
                      <span className="truncate">{label}</span>
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent side="top" align="start" className="space-y-1 text-xs">
                    <div className="font-semibold">{displayName}</div>
                    <div className="font-mono text-[10px] opacity-80">{item.key}</div>
                    {hardwareModel && <div className="font-mono text-[10px] opacity-90">{hardwareModel}</div>}
                    <div className="font-mono text-[11px]">
                      {hasCapacity
                        ? `Req ${item.requestedFormatted} / Alloc ${item.allocatableFormatted} (${item.percent}%) · Cap ${item.capacityFormatted}`
                        : `Req ${item.requestedFormatted}`}
                    </div>
                  </TooltipContent>
                </Tooltip>
              </TooltipProvider>
            );
          })}
          {hidden.length > 0 && (
            <TooltipProvider delayDuration={150}>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Badge variant="secondary" className="h-5 shrink-0 cursor-help px-1.5 font-mono text-[10px]">
                    +{hidden.length}
                  </Badge>
                </TooltipTrigger>
                <TooltipContent side="top" className="space-y-1 font-mono text-[11px]">
                  {hidden.map((h) => {
                    const hasCap = Boolean(allocatable && Object.keys(allocatable).length > 0);
                    return (
                      <div key={h.key}>
                        {h.resolved.displayName} ({h.key}): {hasCap ? `${h.requestedFormatted}/${h.allocatableFormatted}` : h.requestedFormatted}
                      </div>
                    );
                  })}
                </TooltipContent>
              </Tooltip>
            </TooltipProvider>
          )}
        </div>
      )}
      {hasVolumes && (
        <div className="font-mono text-[10px] text-muted-foreground">
          Vol: {volumesInUse ?? 0}/{volumesAttached ?? 0}
        </div>
      )}
    </div>
  );
}

/**
 * Container-level extended resource & ephemeral-storage chips for PodDetailSheet and WorkloadDetailSheet.
 */
export function ContainerExtendedResourceChips({
  extendedRequests,
  extendedLimits,
  ephemeralStorageRequest,
  ephemeralStorageLimit,
  legacyGpuLimit,
}: {
  extendedRequests?: Record<string, string>;
  extendedLimits?: Record<string, string>;
  ephemeralStorageRequest?: string;
  ephemeralStorageLimit?: string;
  legacyGpuLimit?: string;
}) {
  const { i18n } = useTranslation();
  const catalog = useResourceCatalog();

  const entries = useMemo(() => {
    const reqMap: Record<string, string> = { ...(extendedRequests ?? {}) };
    const limMap: Record<string, string> = { ...(extendedLimits ?? {}) };
    if (ephemeralStorageRequest) reqMap['ephemeral-storage'] = ephemeralStorageRequest;
    if (ephemeralStorageLimit) limMap['ephemeral-storage'] = ephemeralStorageLimit;
    if (legacyGpuLimit && !Object.keys(limMap).some((k) => k.toLowerCase().includes('gpu'))) {
      limMap['nvidia.com/gpu'] = legacyGpuLimit;
    }
    const keys = Array.from(new Set([...Object.keys(reqMap), ...Object.keys(limMap)]));
    return keys
      .map((k) => {
        const resolved = resolveExtendedResource(k, catalog, i18n.language);
        const fmt = resolved.definition.value_format;
        const unit = resolved.definition.unit;
        const req = reqMap[k];
        const lim = limMap[k];
        const reqFmt = req ? formatExtendedQuantity(req, fmt, unit) : '';
        const limFmt = lim ? formatExtendedQuantity(lim, fmt, unit) : '';
        const valText = reqFmt && limFmt && reqFmt !== limFmt ? `${reqFmt} / ${limFmt}` : (limFmt || reqFmt);
        return { key: k, resolved, req: reqFmt || '—', lim: limFmt || '—', valText };
      })
      .sort((a, b) => a.resolved.definition.sort_order - b.resolved.definition.sort_order);
  }, [extendedRequests, extendedLimits, ephemeralStorageRequest, ephemeralStorageLimit, legacyGpuLimit, catalog, i18n.language]);

  if (entries.length === 0) return null;

  return (
    <div className="flex flex-wrap gap-1.5 pt-0.5">
      {entries.map((entry) => {
        const { definition, displayName, shortName } = entry.resolved;
        const tone = COLOR_TONE_STYLES[definition.color_tone] ?? COLOR_TONE_STYLES.slate;
        return (
          <TooltipProvider key={entry.key} delayDuration={150}>
            <Tooltip>
              <TooltipTrigger asChild>
                <Badge variant="outline" className={cn('h-5 cursor-help gap-1 px-1.5 font-mono text-[10px] font-medium', tone.badge)}>
                  <CategoryIcon category={definition.category} className="size-2.5 shrink-0" />
                  <span>{shortName}: {entry.valText}</span>
                </Badge>
              </TooltipTrigger>
              <TooltipContent side="top" className="space-y-0.5 text-xs">
                <div className="font-semibold">{displayName}</div>
                <div className="font-mono text-[10px] opacity-80">{entry.key}</div>
                <div className="font-mono text-[11px]">Req: {entry.req} · Lim: {entry.lim}</div>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        );
      })}
    </div>
  );
}

/**
 * Pod-level network resources panel (HostNetwork, Ingress/Egress Bandwidth annotations, Multus secondary interfaces).
 */
export function PodNetworkResourcePanel({ info }: { info?: PodNetworkInfo }) {
  const { t } = useTranslation();
  if (!info) return null;
  const hasAny = Boolean(
    info.host_network
    || info.ingress_bandwidth
    || info.egress_bandwidth
    || (info.requested_networks?.length ?? 0) > 0
    || (info.interfaces?.length ?? 0) > 0,
  );
  if (!hasAny) return null;

  return (
    <div className="space-y-2.5">
      <h3 className="flex items-center gap-1.5 text-sm font-semibold">
        <Network className="size-4 text-cyan-600 dark:text-cyan-400" />
        <span>{t('pods.detail.networkResources', { defaultValue: 'Network Resources & Bandwidth' })}</span>
      </h3>
      <div className="space-y-3 rounded-lg border p-3.5 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          {info.host_network && (
            <Badge variant="outline" className="border-amber-300 bg-amber-50 font-mono text-[10px] text-amber-700 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300">
              hostNetwork: true
            </Badge>
          )}
          {info.dns_policy && (
            <Badge variant="secondary" className="font-mono text-[10px]">
              dnsPolicy: {info.dns_policy}
            </Badge>
          )}
          {info.ingress_bandwidth && (
            <Badge variant="outline" className={cn('font-mono text-[10px]', COLOR_TONE_STYLES.cyan.badge)}>
              Ingress BW: {info.ingress_bandwidth}
            </Badge>
          )}
          {info.egress_bandwidth && (
            <Badge variant="outline" className={cn('font-mono text-[10px]', COLOR_TONE_STYLES.sky.badge)}>
              Egress BW: {info.egress_bandwidth}
            </Badge>
          )}
          {(info.requested_networks ?? []).map((net) => (
            <Badge key={net} variant="outline" className="font-mono text-[10px]">
              CNI: {net}
            </Badge>
          ))}
        </div>

        {(info.interfaces?.length ?? 0) > 0 && (
          <div className="divide-y rounded border bg-muted/20 font-mono text-[11px]">
            {info.interfaces!.map((iface, idx) => (
              <div key={`${iface.name}-${iface.interface ?? idx}`} className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1.5">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="font-semibold text-foreground">{iface.interface || `net${idx}`}</span>
                  <span className="text-muted-foreground">({iface.name})</span>
                  {iface.default && <Badge variant="secondary" className="h-4 px-1 text-[9px]">default</Badge>}
                  {iface.pci_address && <Badge variant="outline" className="h-4 px-1 text-[9px]">PCI {iface.pci_address}</Badge>}
                </div>
                <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
                  {iface.ips && iface.ips.length > 0 && <span className="text-foreground">{iface.ips.join(', ')}</span>}
                  {iface.mac && <span>MAC {iface.mac}</span>}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
