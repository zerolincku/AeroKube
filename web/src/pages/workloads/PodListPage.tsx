import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { Activity, AlertCircle, Box, Bug, CheckCircle2, Cpu, Eye, FolderUp, Network, Plug, ShieldAlert, Sparkles, SquareTerminal, Terminal, Trash2, X, Zap } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type K8sEventItem, type PodItem, type PodMetricsSnapshot, type PodUsageMetric } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildPodDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatBytes, formatCPUMilli, formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { ExtendedResourceCompactCell } from '@/components/clusters/ExtendedResourceWidgets';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { PodDetailSheet, type PodDetailTab } from '@/components/resource-actions/PodDetailSheet';
import { PodDebugContainerDialog, PodPortForwardDialog } from '@/components/resource-actions/PodActionDialogs';
import { PodWebTerminalModal } from '@/components/resource-actions/PodWebTerminalModal';
import { RemoteFileManagerDialog } from '@/components/resource-actions/RemoteFileManagerDialog';
import {
  AutoRefreshControl, BatchActionBar, ConfirmDeleteDialog, K8sDataTable, K8sMetricStrip,
  SearchInput, SelectFilter, TopologyDialog,
  type AutoRefreshInterval, type K8sColumn, type K8sMetricItem,
} from '@/components/k8s/K8sPrimitives';
import { resolveExtendedResource } from '@/lib/extended-resources';
import { formatExtendedQuantity, parseK8sQuantity } from '@/lib/k8s-quantity';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Card } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

const POD_STATUSES = ['Running', 'NotReady', 'Pending', 'Terminating', 'CrashLoopBackOff', 'ImagePullBackOff', 'Succeeded', 'Failed'] as const;

function PodMetricCell({ pod, liveMetric }: { pod: PodItem; liveMetric?: PodUsageMetric }) {
  const { t } = useTranslation();
  const fmtReqLim = (req?: number, lim?: number, fmt?: (n: number) => string) =>
    `${req ? fmt!(req) : t('metrics.tooltip.unset')} / ${lim ? fmt!(lim) : t('metrics.tooltip.unlimited')}`;

  const hasStatic = Boolean(pod.cpu_request_milli || pod.cpu_limit_milli || pod.memory_request_bytes || pod.memory_limit_bytes);
  const extEntries = Object.entries(
    (pod.extended_requests && Object.keys(pod.extended_requests).length > 0)
      ? pod.extended_requests
      : (pod.extended_limits ?? {}),
  );

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip>
        <TooltipTrigger asChild>
          {liveMetric ? (
            <div className="inline-block cursor-help space-y-0.5">
              <div className="text-emerald-600 dark:text-emerald-400">{formatCPUMilli(liveMetric.cpu_milli)}</div>
              <div className="text-muted-foreground">{formatBytes(liveMetric.memory_bytes)}</div>
            </div>
          ) : hasStatic ? (
            <div className="inline-block cursor-help space-y-0.5 text-[10px] text-muted-foreground">
              <div>CPU: {pod.cpu_request_milli ? formatCPUMilli(pod.cpu_request_milli) : '—'}/{pod.cpu_limit_milli ? formatCPUMilli(pod.cpu_limit_milli) : '∞'}</div>
              <div>Mem: {pod.memory_request_bytes ? formatBytes(pod.memory_request_bytes) : '—'}/{pod.memory_limit_bytes ? formatBytes(pod.memory_limit_bytes) : '∞'}</div>
            </div>
          ) : (
            <span className="cursor-help text-muted-foreground">—</span>
          )}
        </TooltipTrigger>
        <TooltipContent side="top" align="start" className="w-72 space-y-2 p-3 text-xs">
          <div className="font-semibold">{t('metrics.tooltip.podTitle')}</div>
          <div className="space-y-1.5 font-mono text-[11px]">
            <div className="space-y-0.5">
              <div className="flex items-center justify-between gap-3">
                <span className="font-semibold">CPU</span>
                {liveMetric && <span className="font-semibold">{t('metrics.liveLabel')} {formatCPUMilli(liveMetric.cpu_milli)}</span>}
              </div>
              <div className="flex items-center justify-between gap-3 opacity-85">
                <span>Request / Limit</span><span>{fmtReqLim(pod.cpu_request_milli, pod.cpu_limit_milli, formatCPUMilli)}</span>
              </div>
            </div>
            <div className="space-y-0.5 border-t border-background/20 pt-1.5">
              <div className="flex items-center justify-between gap-3">
                <span className="font-semibold">Memory</span>
                {liveMetric && <span className="font-semibold">{t('metrics.liveLabel')} {formatBytes(liveMetric.memory_bytes)}</span>}
              </div>
              <div className="flex items-center justify-between gap-3 opacity-85">
                <span>Request / Limit</span><span>{fmtReqLim(pod.memory_request_bytes, pod.memory_limit_bytes, formatBytes)}</span>
              </div>
            </div>
          </div>
          {liveMetric?.containers && liveMetric.containers.length > 0 && (
            <div className="space-y-1 border-t border-background/20 pt-1.5">
              <div className="text-[11px] font-medium opacity-80">{t('metrics.tooltip.podContainers')}</div>
              <div className="space-y-1 font-mono text-[11px]">
                {liveMetric.containers.map((c) => {
                  const spec = pod.containers.find((pc) => !pc.init && pc.name === c.name);
                  return (
                    <div key={c.name} className="space-y-0.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-medium opacity-90">{c.name}</span>
                        <span className="shrink-0">{formatCPUMilli(c.cpu_milli)} · {formatBytes(c.memory_bytes)}</span>
                      </div>
                      {spec && (spec.cpu_request_milli || spec.cpu_limit_milli || spec.memory_request_bytes || spec.memory_limit_bytes) ? (
                        <div className="flex items-center justify-between gap-2 text-[10px] opacity-70">
                          <span>Req / Lim</span>
                          <span>
                            {spec.cpu_request_milli ? formatCPUMilli(spec.cpu_request_milli) : '—'}/{spec.cpu_limit_milli ? formatCPUMilli(spec.cpu_limit_milli) : '∞'}
                            {' · '}
                            {spec.memory_request_bytes ? formatBytes(spec.memory_request_bytes) : '—'}/{spec.memory_limit_bytes ? formatBytes(spec.memory_limit_bytes) : '∞'}
                          </span>
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
          {extEntries.length > 0 && (
            <div className="space-y-1 border-t border-background/20 pt-1.5 font-mono text-[11px]">
              <div className="font-sans text-[11px] font-medium opacity-80">
                {t('nodes.detail.extendedResources', { defaultValue: 'Extended Resources' })}
              </div>
              {extEntries.map(([k, v]) => (
                <div key={k} className="flex items-center justify-between gap-3">
                  <span className="truncate opacity-85">{k}</span>
                  <span className="shrink-0 font-semibold">{v}</span>
                </div>
              ))}
            </div>
          )}
          {liveMetric?.timestamp && (
            <div className="border-t border-background/20 pt-1.5 text-[10px] opacity-75">
              {t('metrics.tooltip.sampledAt', { time: formatDateTime(liveMetric.timestamp) })}
            </div>
          )}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

export default function PodListPage() {
  const { t, i18n } = useTranslation();
  const catalog = useResourceCatalog();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'workloads.write');
  const canExec = can(identity, 'pods.exec');
  const canUseAI = can(identity, 'ai.use');
  const [searchParams, setSearchParams] = useSearchParams();
  const urlLabelSelector = searchParams.get('label_selector') ?? '';
  const urlNodeFilter = searchParams.get('node') ?? '';
  const initialView = searchParams.get('view') === 'events' ? 'events' : 'pods';

  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [view, setView] = useState<'pods' | 'events'>(initialView);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [nodeInput, setNodeInput] = useState(urlNodeFilter);
  const [selectorInput, setSelectorInput] = useState(urlLabelSelector);
  const debouncedNode = useDebouncedValue(nodeInput, 250);
  const debouncedSelector = useDebouncedValue(selectorInput, 250);
  const syncedUrlRef = useRef({ node: urlNodeFilter, selector: urlLabelSelector });

  useEffect(() => {
    if (syncedUrlRef.current.node !== urlNodeFilter) {
      syncedUrlRef.current.node = urlNodeFilter;
      queueMicrotask(() => setNodeInput(urlNodeFilter));
    }
    if (syncedUrlRef.current.selector !== urlLabelSelector) {
      syncedUrlRef.current.selector = urlLabelSelector;
      queueMicrotask(() => setSelectorInput(urlLabelSelector));
    }
  }, [urlNodeFilter, urlLabelSelector]);

  useEffect(() => {
    const settledNode = debouncedNode.trim();
    const settledSelector = debouncedSelector.trim();
    const nodeSettled = settledNode === nodeInput.trim();
    const selectorSettled = settledSelector === selectorInput.trim();
    const shouldSyncNode = nodeSettled && settledNode !== urlNodeFilter;
    const shouldSyncSelector = selectorSettled && settledSelector !== urlLabelSelector;
    if (!shouldSyncNode && !shouldSyncSelector) return;

    const next = new URLSearchParams(searchParams);
    if (shouldSyncNode) {
      syncedUrlRef.current.node = settledNode;
      if (settledNode) next.set('node', settledNode);
      else next.delete('node');
    }
    if (shouldSyncSelector) {
      syncedUrlRef.current.selector = settledSelector;
      if (settledSelector) next.set('label_selector', settledSelector);
      else next.delete('label_selector');
    }
    setSearchParams(next, { replace: true });
  }, [debouncedNode, debouncedSelector, nodeInput, selectorInput, urlNodeFilter, urlLabelSelector, searchParams, setSearchParams]);

  const [statusFilter, setStatusFilter] = useState('all');
  const [eventTypeFilter, setEventTypeFilter] = useState('all');
  const [eventKindFilter, setEventKindFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(initialView === 'events' ? 50 : 20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);

  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string; tab: PodDetailTab } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [terminalPod, setTerminalPod] = useState<PodItem | null>(null);
  const [filePod, setFilePod] = useState<PodItem | null>(null);
  const [debugPod, setDebugPod] = useState<PodItem | null>(null);
  const [portForwardPod, setPortForwardPod] = useState<{ name: string; namespace: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [forceDeleteTarget, setForceDeleteTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleting, setDeleting] = useState(false);

  const effectiveNodeFilter = debouncedNode.trim();
  const effectiveLabelSelector = debouncedSelector.trim();

  const clearParam = (key: string) => {
    const next = new URLSearchParams(searchParams);
    next.delete(key);
    if (key === 'node') {
      syncedUrlRef.current.node = '';
      setNodeInput('');
    }
    if (key === 'label_selector') {
      syncedUrlRef.current.selector = '';
      setSelectorInput('');
    }
    setSearchParams(next);
    setPage(1);
    setSelectedKeys(new Set());
  };

  const fetchPodOrEvents = useCallback(async () => {
    const emptyMetrics: PodMetricsSnapshot = { available: false, items: {} };
    if (!selectedClusterId || !selectedNamespace) return { pods: [] as PodItem[], events: [] as K8sEventItem[], total: 0, podMetrics: emptyMetrics };
    if (view === 'pods') {
      const [res, metricsRes] = await Promise.all([
        k8sResourcesApi.listPods(selectedClusterId, selectedNamespace, {
          page, page_size: pageSize, search: debouncedSearch.trim() || undefined,
          status: statusFilter === 'all' ? undefined : statusFilter,
          node: effectiveNodeFilter || undefined,
          label_selector: effectiveLabelSelector || undefined,
          ...toSortParams(sort),
        }),
        k8sResourcesApi.getPodMetrics(selectedClusterId, selectedNamespace).catch(() => emptyMetrics),
      ]);
      return { pods: res.items, events: [] as K8sEventItem[], total: res.total, podMetrics: metricsRes };
    }
    const res = await k8sResourcesApi.listEvents(selectedClusterId, selectedNamespace, {
      page,
      page_size: pageSize,
      type: eventTypeFilter === 'all' ? undefined : eventTypeFilter,
      involved_kind: eventKindFilter === 'all' ? undefined : eventKindFilter,
      search: debouncedSearch.trim() || undefined,
      ...toSortParams(sort),
    });
    return { pods: [] as PodItem[], events: res.items, total: res.total, podMetrics: emptyMetrics };
  }, [selectedClusterId, selectedNamespace, view, page, pageSize, debouncedSearch, statusFilter, eventTypeFilter, eventKindFilter, effectiveNodeFilter, effectiveLabelSelector, sort]);

  const { data: pageData, loading, error, refetch: loadData, mutate } = useFetchData(fetchPodOrEvents, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${view}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${eventTypeFilter}:${eventKindFilter}:${effectiveNodeFilter}:${effectiveLabelSelector}:${sortRequestKey(sort)}`,
  });

  const pods = useMemo(() => pageData?.pods ?? [], [pageData]);
  const events = pageData?.events ?? [];
  const total = pageData?.total ?? 0;
  const podMetrics = pageData?.podMetrics;
  const showPodMetrics = Boolean(podMetrics?.available);
  const hasExtendedPods = pods.some(
    (p) => (p.extended_requests && Object.keys(p.extended_requests).length > 0)
      || (p.extended_limits && Object.keys(p.extended_limits).length > 0),
  );

  const podSummaryMetrics = useMemo<K8sMetricItem[]>(() => {
    let runningCount = 0;
    let attentionCount = 0;
    let extendedPodCount = 0;
    const extTotals = new Map<string, number>();

    for (const p of pods) {
      const s = p.status.toLowerCase();
      if (s === 'running') runningCount += 1;
      else if (s !== 'succeeded' && s !== 'completed') attentionCount += 1;

      const extMap = (p.extended_requests && Object.keys(p.extended_requests).length > 0)
        ? p.extended_requests
        : p.extended_limits;
      if (extMap && Object.keys(extMap).length > 0) {
        extendedPodCount += 1;
        for (const [k, raw] of Object.entries(extMap)) {
          const val = parseK8sQuantity(raw);
          if (val !== null && val > 0) {
            extTotals.set(k, (extTotals.get(k) ?? 0) + val);
          }
        }
      }
    }

    const runningRate = pods.length > 0 ? Math.round((runningCount / pods.length) * 100) : 0;
    const topExt = Array.from(extTotals.entries()).sort((a, b) => b[1] - a[1])[0];
    const topExtBadge = topExt
      ? (() => {
          const meta = resolveExtendedResource(topExt[0], catalog);
          return `${meta.shortName}: ${formatExtendedQuantity(String(topExt[1]), meta.definition.value_format, meta.definition.unit)}`;
        })()
      : undefined;

    return [
      {
        key: 'total',
        label: t('pods.kpi.total'),
        value: total,
        subtext: t('pods.kpi.unitPods'),
        icon: <Box className="h-4 w-4" />,
        tone: 'primary',
        onClick: () => { setStatusFilter('all'); setPage(1); setSelectedKeys(new Set()); },
      },
      {
        key: 'running',
        label: t('pods.kpi.running'),
        value: runningCount,
        badge: pods.length > 0 ? t('pods.kpi.runningRate', { rate: runningRate }) : undefined,
        icon: <CheckCircle2 className="h-4 w-4" />,
        tone: 'success',
        active: statusFilter === 'Running',
        onClick: () => { setStatusFilter((prev) => (prev === 'Running' ? 'all' : 'Running')); setPage(1); setSelectedKeys(new Set()); },
      },
      {
        key: 'attention',
        label: t('pods.kpi.attention'),
        value: attentionCount,
        badge: attentionCount > 0 ? t('pods.kpi.needsAttention') : t('pods.kpi.allGood'),
        icon: <AlertCircle className="h-4 w-4" />,
        tone: attentionCount > 0 ? 'danger' : 'neutral',
        active: statusFilter === 'Pending',
        onClick: () => { setStatusFilter((prev) => (prev === 'Pending' ? 'all' : 'Pending')); setPage(1); setSelectedKeys(new Set()); },
      },
      {
        key: 'extended',
        label: t('pods.kpi.extended'),
        value: extendedPodCount,
        badge: topExtBadge ?? t('pods.kpi.noneExtended'),
        icon: <Cpu className="h-4 w-4" />,
        tone: extendedPodCount > 0 ? 'violet' : 'neutral',
      },
    ];
  }, [pods, total, catalog, statusFilter, t]);

  const handleBatchDeletePods = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchBusy(true);
    try {
      const targets = Array.from(selectedKeys).map((k) => {
        const idx = k.indexOf('/');
        return { namespace: k.slice(0, idx), name: k.slice(idx + 1) };
      });
      const res = await Promise.allSettled(
        targets.map((p) => k8sResourcesApi.deletePod(selectedClusterId, p.namespace, p.name)),
      );
      const failed = res.filter((r) => r.status === 'rejected').length;
      const ok = res.length - failed;
      if (ok > 0) toast.success(t('pods.toast.batchDeleted', { defaultValue: 'Deleted {{count}} Pod(s)', count: ok }));
      if (failed > 0) toast.error(t('pods.toast.batchPartialFailed', { defaultValue: '{{count}} Pod(s) failed to delete', count: failed }));
      setSelectedKeys(new Set());
      await loadData();
    } finally {
      setBatchBusy(false);
    }
  };

  const handleEvictPod = async (pod: PodItem) => {
    if (!selectedClusterId) return;
    try {
      await k8sResourcesApi.evictPod(selectedClusterId, pod.namespace, pod.name);
      toast.success(t('pods.toast.evicted', { defaultValue: 'Evicted Pod "{{name}}"', name: pod.name }));
      await loadData();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const fileContainer = filePod ? (filePod.containers.find((c) => !c.init)?.name || filePod.containers[0]?.name || '') : '';

  const podCols: K8sColumn<PodItem>[] = [
    {
      header: t('pods.columns.name'), headClassName: hasExtendedPods ? 'w-[16%]' : 'w-[17%]',
      sortKey: 'name', sortValue: (p) => p.name,
      render: (pod) => (
        <>
          <TruncatedText text={pod.name} mono onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })} className="font-semibold text-foreground transition-colors hover:text-primary hover:underline" />
          {pod.owner_kind && pod.owner_name && <TruncatedText text={`${pod.owner_kind}/${pod.owner_name}`} mono className="mt-0.5 text-[11px] text-muted-foreground" />}
        </>
      ),
    },
    {
      header: t('pods.columns.namespace'), headClassName: hasExtendedPods ? 'w-[9%]' : 'w-[10%]',
      sortKey: 'namespace', sortValue: (p) => p.namespace,
      render: (p) => <TruncatedBadge variant="secondary" text={p.namespace} className="font-mono text-[11px] font-normal" />,
    },
    {
      header: t('pods.columns.status'), headClassName: hasExtendedPods ? 'w-[10%]' : 'w-[11%]',
      sortKey: 'status', sortValue: (p) => p.status,
      render: (p) => { const s = p.status.toLowerCase(); return <StatusBadge status={s} dot label={t(`pods.status.${s}`, { defaultValue: p.status })} />; },
    },
    {
      header: t('pods.columns.ready'), headClassName: hasExtendedPods ? 'w-[6%]' : 'w-[7%]', cellClassName: 'font-mono text-xs',
      sortKey: 'ready_containers', sortValue: (p) => p.ready_containers,
      render: (p) => `${p.ready_containers} / ${p.total_containers}`,
    },
    {
      header: t('pods.columns.restarts'), headClassName: 'w-[6%]', cellClassName: 'font-mono text-xs',
      sortKey: 'restarts', sortValue: (p) => p.restarts,
      render: (p) => <span className={p.restarts > 0 ? 'font-semibold text-amber-600 dark:text-amber-400' : ''}>{p.restarts}</span>,
    },
    {
      header: showPodMetrics ? t('metrics.cpuMemColumn') : t('nodes.detail.requestsLimits'),
      headClassName: hasExtendedPods ? 'w-[12%]' : 'w-[13%]', cellClassName: 'font-mono text-[11px]',
      render: (p: PodItem) => <PodMetricCell pod={p} liveMetric={showPodMetrics ? podMetrics?.items[`${p.namespace}/${p.name}`] : undefined} />,
    },
    ...(hasExtendedPods ? [{
      header: t('pods.columns.extendedResources', { defaultValue: 'Extended' }),
      headClassName: 'w-[8%]', cellClassName: 'overflow-hidden',
      render: (p: PodItem) => {
        const extMap = (p.extended_requests && Object.keys(p.extended_requests).length > 0)
          ? p.extended_requests
          : (p.extended_limits && Object.keys(p.extended_limits).length > 0 ? p.extended_limits : undefined);
        return <ExtendedResourceCompactCell requested={extMap} maxVisible={1} singleLine />;
      },
    }] : []),
    {
      header: t('pods.columns.podIP'), headClassName: hasExtendedPods ? 'w-[8%]' : 'w-[9%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground',
      sortKey: 'pod_ip', sortValue: (p) => p.pod_ip || '',
      render: (p) => p.pod_ip || '—',
    },
    {
      header: t('pods.columns.node'), headClassName: hasExtendedPods ? 'w-[11%]' : 'w-[11%]', cellClassName: 'text-xs text-muted-foreground',
      sortKey: 'node_name', sortValue: (p) => p.node_name || '',
      render: (p) => <TruncatedText text={p.node_name || '—'} mono />,
    },
    {
      header: t('pods.columns.createdAt'), headClassName: hasExtendedPods ? 'w-[9%]' : 'w-[11%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground',
      sortKey: 'created_at', sortValue: (p) => p.created_at || '',
      render: (p) => formatDateTime(p.created_at),
    },
    {
      header: t('pods.columns.actions'), headClassName: 'w-[5%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (pod) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: pod.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}>{t('pods.actions.detail')}</ActionMenuItem>
          <ActionMenuItem icon={<Terminal className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'logs' })}>{t('pods.actions.logs')}</ActionMenuItem>
          <ActionMenuItem icon={<Activity className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'events' })}>{t('pods.actions.events')}</ActionMenuItem>
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget({ name: pod.name, namespace: pod.namespace })}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {canUseAI && selectedClusterId && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => launchAiPrompt(buildPodDiagnoseLaunch({ clusterId: selectedClusterId, namespace: pod.namespace, podName: pod.name, lang: i18n.language }))}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canExec && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={<SquareTerminal className="h-4 w-4" />} onClick={() => setTerminalPod(pod)}>{t('pods.actions.terminal')}</ActionMenuItem>
              <ActionMenuItem icon={<FolderUp className="h-4 w-4" />} onClick={() => setFilePod(pod)}>{t('fileTransfer.openButton')}</ActionMenuItem>
              <ActionMenuItem icon={<Bug className="h-4 w-4" />} onClick={() => setDebugPod(pod)}>{t('pods.actions.debugContainer', { defaultValue: 'Debug Container' })}</ActionMenuItem>
              <ActionMenuItem icon={<Plug className="h-4 w-4" />} onClick={() => setPortForwardPod({ name: pod.name, namespace: pod.namespace })}>{t('pods.actions.portForward', { defaultValue: 'Port-Forward' })}</ActionMenuItem>
            </>
          )}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem className="text-amber-600 focus:text-amber-600 dark:text-amber-400" icon={<ShieldAlert className="h-4 w-4" />} onClick={() => void handleEvictPod(pod)}>
                {t('pods.actions.evict', { defaultValue: 'Evict' })}
              </ActionMenuItem>
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteTarget({ name: pod.name, namespace: pod.namespace })}>{t('pods.actions.delete')}</ActionMenuItem>
              <ActionMenuItem variant="destructive" icon={<Zap className="h-4 w-4" />} onClick={() => setForceDeleteTarget({ name: pod.name, namespace: pod.namespace })}>
                {t('pods.actions.forceDelete', { defaultValue: 'Force Delete' })}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const eventCols: K8sColumn<K8sEventItem>[] = [
    { header: t('pods.eventColumns.type'), headClassName: 'w-[8%]', sortKey: 'type', sortValue: (e) => e.type, render: (ev) => <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} /> },
    { header: t('pods.eventColumns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', sortValue: (e) => e.namespace, render: (ev) => <TruncatedBadge variant="secondary" text={ev.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('pods.eventColumns.reason'), headClassName: 'w-[20%]',
      render: (ev) => (
        <>
          <div className="truncate font-mono text-xs font-semibold">{ev.reason}</div>
          <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">
            <Badge variant="outline" className="mr-1 font-mono text-[10px]">{ev.involved_kind}</Badge>
            {ev.involved_name}
          </div>
        </>
      ),
    },
    { header: t('pods.eventColumns.message'), headClassName: 'w-[28%]', cellClassName: 'text-xs leading-relaxed whitespace-normal', render: (ev) => ev.message },
    { header: t('pods.eventColumns.count'), headClassName: 'w-[6%]', cellClassName: 'font-mono text-xs', sortKey: 'count', sortValue: (e) => e.count, render: (ev) => `×${ev.count}` },
    { header: t('pods.eventColumns.source'), headClassName: 'w-[10%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (ev) => ev.source || '—' },
    { header: t('pods.eventColumns.firstSeen', { defaultValue: 'First' }), headClassName: 'w-[9%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (ev) => formatDateTime(ev.first_seen) },
    { header: t('pods.eventColumns.lastSeen'), headClassName: 'w-[9%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', sortKey: 'last_seen', sortValue: (e) => e.last_seen, render: (ev) => formatDateTime(ev.last_seen) },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('pods.title')} description={t('pods.subtitle')}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void loadData()} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); setSelectedKeys(new Set()); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); setSelectedKeys(new Set()); }}
              onRefresh={() => void loadData()} refreshing={loading}
            />
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadData()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <>
          {view === 'pods' && <K8sMetricStrip items={podSummaryMetrics} />}
          <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b border-border/55 bg-card px-4 py-3.5 lg:flex-row lg:items-center lg:justify-between">
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-3">
              <Tabs value={view} onValueChange={(next) => { setView(next as 'pods' | 'events'); setPage(1); setSelectedKeys(new Set()); }}>
                <TabsList>
                  <TabsTrigger value="pods">{t('pods.viewPods')}</TabsTrigger>
                  <TabsTrigger value="events">{t('pods.viewEvents')}</TabsTrigger>
                </TabsList>
              </Tabs>
              {urlNodeFilter && view === 'pods' && (
                <Badge variant="secondary" className="max-w-full gap-1.5 font-mono text-xs sm:max-w-[260px]">
                  <span className="truncate" title={urlNodeFilter}>{t('pods.nodeFilter', { node: urlNodeFilter })}</span>
                  <button type="button" aria-label={t('pods.clearFilter')} onClick={() => clearParam('node')} className="shrink-0 rounded-full p-0.5 hover:bg-muted"><X className="h-3 w-3" /></button>
                </Badge>
              )}
              {urlLabelSelector && view === 'pods' && (
                <TooltipProvider delayDuration={150}>
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Badge variant="secondary" className="max-w-full cursor-help gap-1.5 font-mono text-xs sm:max-w-[360px]">
                        <span className="truncate">{t('pods.selectorFilter', { selector: urlLabelSelector })}</span>
                        <button type="button" aria-label={t('pods.clearFilter')} onClick={() => clearParam('label_selector')} className="shrink-0 rounded-full p-0.5 hover:bg-muted"><X className="h-3 w-3" /></button>
                      </Badge>
                    </TooltipTrigger>
                    <TooltipContent side="bottom" align="start" className="max-w-md break-all font-mono text-xs">
                      {urlLabelSelector.split(',').map((pair, idx) => <div key={idx}>{pair}</div>)}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-2">
              <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); setSelectedKeys(new Set()); }} placeholder={view === 'pods' ? t('pods.searchPlaceholder') : t('pods.eventsSearchPlaceholder')} className="w-full sm:w-96" />
              {view === 'pods' ? (
                <>
                  <Input
                    value={nodeInput}
                    onChange={(e) => { setNodeInput(e.target.value); setPage(1); setSelectedKeys(new Set()); }}
                    placeholder={t('pods.filters.nodePlaceholder', { defaultValue: 'Filter node...' })}
                    aria-label={t('pods.columns.node')}
                    className="h-9 w-36 font-mono text-xs"
                  />
                  <Input
                    value={selectorInput}
                    onChange={(e) => { setSelectorInput(e.target.value); setPage(1); setSelectedKeys(new Set()); }}
                    placeholder={t('pods.filters.selectorPlaceholder', { defaultValue: 'app=nginx,...' })}
                    aria-label={t('workloads.detail.selector')}
                    className="h-9 w-40 font-mono text-xs"
                  />
                  <SelectFilter
                    value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); setSelectedKeys(new Set()); }} ariaLabel={t('pods.columns.status')}
                    options={[{ value: 'all', label: t('pods.allStatuses') }, ...POD_STATUSES.map((s) => ({ value: s, label: t(`pods.status.${s.toLowerCase()}`) }))]}
                  />
                </>
              ) : (
                <>
                  <SelectFilter
                    value={eventKindFilter} onChange={(v) => { setEventKindFilter(v); setPage(1); }} ariaLabel={t('pods.events.filterInvolvedKind', { defaultValue: 'Filter by resource kind' })} width="w-40"
                    options={[
                      { value: 'all', label: t('pods.events.allInvolvedKinds', { defaultValue: 'All Kinds' }) },
                      { value: 'Pod', label: 'Pod' },
                      { value: 'Deployment', label: 'Deployment' },
                      { value: 'ReplicaSet', label: 'ReplicaSet' },
                      { value: 'StatefulSet', label: 'StatefulSet' },
                      { value: 'DaemonSet', label: 'DaemonSet' },
                      { value: 'Job', label: 'Job' },
                      { value: 'PersistentVolumeClaim', label: 'PVC' },
                      { value: 'Node', label: 'Node' },
                    ]}
                  />
                  <SelectFilter
                    value={eventTypeFilter} onChange={(v) => { setEventTypeFilter(v); setPage(1); }} ariaLabel={t('pods.eventColumns.type')} width="w-36"
                    options={[{ value: 'all', label: t('pods.allEventTypes') }, { value: 'Warning', label: t('pods.eventTypes.warning') }, { value: 'Normal', label: t('pods.eventTypes.normal') }]}
                  />
                </>
              )}
            </div>
          </div>

          {view === 'pods' && canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchDeletePods()}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('pods.actions.delete')}
                </Button>
              </BatchActionBar>
            </div>
          )}

          {view === 'pods' ? (
            <K8sDataTable
              columns={podCols}
              items={pods}
              rowKey={(p) => `${p.namespace}/${p.name}`}
              loading={loading}
              minWidth="min-w-[1220px] table-fixed"
              dimOnLoading
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              rowClassName={(p) => {
                const s = p.status.toLowerCase();
                if (['failed', 'crashloopbackoff', 'imagepullbackoff', 'errimagepull', 'oomkilled', 'evicted', 'notready'].includes(s)) {
                  return 'shadow-[inset_3px_0_0_hsl(var(--status-danger))]';
                }
                if (s === 'pending' || s === 'terminating') {
                  return 'shadow-[inset_3px_0_0_hsl(var(--status-warning))]';
                }
                return undefined;
              }}
              emptyIcon={<Box className="h-6 w-6 text-muted-foreground" />}
              emptyTitle={t('pods.emptyTitle')}
              emptyDescription={t('pods.emptyDescription')}
            />
          ) : (
            <K8sDataTable
              columns={eventCols}
              items={events}
              rowKey={(ev) => `${ev.namespace}/${ev.name}:${ev.last_seen}:${ev.reason}`}
              loading={loading}
              minWidth="min-w-[1140px] table-fixed"
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              emptyIcon={<Activity className="h-6 w-6 text-muted-foreground" />}
              emptyTitle={t('pods.emptyEventsTitle')}
              emptyDescription={t('pods.emptyEventsDescription')}
            />
          )}

          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={(p) => { setPage(p); setSelectedKeys(new Set()); }}
              onPageSizeChange={(n) => { setPageSize(n); setPage(1); setSelectedKeys(new Set()); }}
              className="bg-card px-5"
            />
          )}
          </Card>
        </>
      )}

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={selectedClusterId}
        namespace={inspectPod?.namespace ?? ''}
        podName={inspectPod?.name ?? ''}
        initialTab={inspectPod?.tab ?? 'info'}
        onOpenChange={(o) => { if (!o) setInspectPod(null); }}
        onUpdated={() => void loadData()}
      />
      <PodWebTerminalModal open={Boolean(terminalPod)} clusterId={selectedClusterId} namespace={terminalPod?.namespace ?? ''} podName={terminalPod?.name ?? ''} initialContainers={terminalPod?.containers} onOpenChange={(o) => { if (!o) setTerminalPod(null); }} />

      {filePod && (
        <RemoteFileManagerDialog
          open={Boolean(filePod)}
          onOpenChange={(o) => { if (!o) setFilePod(null); }}
          title={t('fileTransfer.podTitle', { name: filePod.name })}
          subtitle={fileContainer ? `${filePod.namespace} · ${fileContainer}` : filePod.namespace}
          initialPath="/"
          listFiles={(p) => k8sResourcesApi.listPodFiles(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p)}
          uploadFile={(d, f, onP) => k8sResourcesApi.uploadPodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, d, f, onP)}
          downloadFile={(p) => k8sResourcesApi.downloadPodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p)}
          onMkdir={async (p) => { await k8sResourcesApi.mkdirPodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p); }}
          onDeleteFile={async (p) => { await k8sResourcesApi.deletePodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p); }}
          onRenameFile={async (o, n) => { await k8sResourcesApi.renamePodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, o, n); }}
          onReadFile={(p) => k8sResourcesApi.readPodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p)}
          onWriteFile={async (p, c) => { await k8sResourcesApi.writePodFile(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p, c); }}
          onDownloadArchive={(p) => k8sResourcesApi.downloadPodArchive(selectedClusterId, filePod.namespace, filePod.name, fileContainer, p)}
        />
      )}

      <TopologyDialog
        open={Boolean(topologyTarget)} clusterId={selectedClusterId} namespace={topologyTarget?.namespace}
        titleSuffix={topologyTarget?.name ?? ''} podName={topologyTarget?.name}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setInspectPod({ name: podName, namespace: podNs || topologyTarget?.namespace || '', tab: 'info' })}
      />

      <PodDebugContainerDialog
        open={Boolean(debugPod)}
        clusterId={selectedClusterId}
        namespace={debugPod?.namespace ?? ''}
        podName={debugPod?.name ?? ''}
        containers={debugPod?.containers ?? []}
        onOpenChange={(o) => { if (!o) setDebugPod(null); }}
        onCreated={() => void loadData()}
      />

      <PodPortForwardDialog
        open={Boolean(portForwardPod)}
        clusterId={selectedClusterId}
        namespace={portForwardPod?.namespace ?? ''}
        podName={portForwardPod?.name ?? ''}
        onOpenChange={(o) => { if (!o) setPortForwardPod(null); }}
      />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('pods.deleteDialog.title')}
        description={t('pods.deleteDialog.description', { name: deleteTarget?.name ?? '', namespace: deleteTarget?.namespace ?? '' })}
        confirmLabel={t('pods.actions.delete')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deletePod(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const nextPods = prev.pods.filter((p) => !(p.namespace === deleteTarget.namespace && p.name === deleteTarget.name));
              return { ...prev, pods: nextPods, total: Math.max(0, prev.total - (prev.pods.length - nextPods.length)) };
            });
            toast.success(t('pods.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void loadData();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={Boolean(forceDeleteTarget)}
        title={t('pods.forceDeleteDialog.title', { defaultValue: 'Force Delete Pod' })}
        description={t('pods.forceDeleteDialog.description', { defaultValue: 'Immediately force delete Pod "{{name}}" with gracePeriodSeconds=0?', name: forceDeleteTarget?.name ?? '' })}
        confirmLabel={t('pods.actions.forceDelete', { defaultValue: 'Force Delete' })}
        busy={deleting}
        onClose={() => setForceDeleteTarget(null)}
        onConfirm={async () => {
          if (!forceDeleteTarget || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.forceDeletePod(selectedClusterId, forceDeleteTarget.namespace, forceDeleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const nextPods = prev.pods.filter((p) => !(p.namespace === forceDeleteTarget.namespace && p.name === forceDeleteTarget.name));
              return { ...prev, pods: nextPods, total: Math.max(0, prev.total - (prev.pods.length - nextPods.length)) };
            });
            toast.success(t('pods.toast.forceDeleted', { defaultValue: 'Force deleted Pod "{{name}}"', name: forceDeleteTarget.name }));
            setForceDeleteTarget(null);
            void loadData();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />
    </div>
  );
}
