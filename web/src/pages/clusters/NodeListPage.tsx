import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Activity, Ban, Box, CheckCircle2, Cpu, Eye, HardDrive, LayoutGrid, List, LogOut, Server, Sparkles, SquareTerminal, Tags,
} from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import { k8sResourcesApi, type NodeMetricsSnapshot } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { buildNodeDiagnoseLaunch } from '@/lib/ai-diagnose';
import {
  calcOversubscriptionPercent, calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime,
} from '@/lib/format';
import { compareTableSortValues, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { K8sLabelsCell } from '@/components/clusters/K8sLabelsCell';
import { NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { ExtendedResourceCompactCell, ExtendedResourceSummaryStrip } from '@/components/clusters/ExtendedResourceWidgets';
import { aggregateNodeExtendedResources, buildExtendedAllocations } from '@/lib/extended-resources';
import { formatExtendedQuantity, parseK8sQuantity } from '@/lib/k8s-quantity';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { NodeDetailSheet, NodeDrainDialog, NodeMetaDialog } from '@/components/resource-actions/NodeDetailSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { ALL_NAMESPACES, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, BatchActionBar, ClusterOnlySelector, K8sDataTable, SearchInput, SelectFilter,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { StatusBadge } from '@/components/ui/status-badge';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';

function getNodePressures(n: ClusterNode): string[] {
  const out: string[] = [];
  if (n.memory_pressure) out.push('MemoryPressure');
  if (n.disk_pressure) out.push('DiskPressure');
  if (n.pid_pressure) out.push('PIDPressure');
  if (n.network_unavailable) out.push('NetworkUnavailable');
  return out;
}

export default function NodeListPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canSSH = can(identity, 'nodes.ssh');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canUseAI = can(identity, 'ai.use');
  const { clusters, clustersLoaded, selectedClusterId, setClusterId } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [roleFilter, setRoleFilter] = useState('all');
  const [pressureFilter, setPressureFilter] = useState('all');
  const [resourceFilter, setResourceFilter] = useState('');
  const resourceCatalog = useResourceCatalog();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);
  const [viewMode, setViewMode] = useState<'table' | 'blades'>('table');

  const [drainTarget, setDrainTarget] = useState<ClusterNode | null>(null);
  const [metaTarget, setMetaTarget] = useState<ClusterNode | null>(null);
  const [sshTarget, setSshTarget] = useState<ClusterNode | null>(null);
  const [detailTargetName, setDetailTargetName] = useState<string | null>(null);
  const [detailRefreshTick, setDetailRefreshTick] = useState(0);

  const handleClusterChange = (id: string) => {
    setSelectedKeys(new Set());
    setPage(1);
    setClusterId(id);
  };

  const fetchNodes = useCallback(async () => {
    const empty: NodeMetricsSnapshot = { available: false, items: {} };
    if (!selectedClusterId) return { nodes: [] as ClusterNode[], metrics: empty };
    const [nodes, metrics] = await Promise.all([
      clustersApi.listNodes(selectedClusterId),
      k8sResourcesApi.getNodeMetrics(selectedClusterId).catch(() => empty),
    ]);
    return { nodes, metrics };
  }, [selectedClusterId]);

  const { data: nodesData, loading, error, refetch: loadNodes } = useFetchData(fetchNodes, { requestKey: `nodes:${selectedClusterId}` });
  const nodeMetrics = nodesData?.metrics;

  const allNodes = useMemo(() => nodesData?.nodes ?? [], [nodesData?.nodes]);

  const availableRoles = useMemo(() => {
    const set = new Set<string>();
    allNodes.forEach((n) => n.roles.forEach((r) => set.add(r)));
    return Array.from(set).sort();
  }, [allNodes]);

  const extendedSummary = useMemo(
    () => aggregateNodeExtendedResources(allNodes, resourceCatalog, i18n.language),
    [allNodes, resourceCatalog, i18n.language],
  );

  const filtered = useMemo(() => {
    const q = debouncedSearch.trim().toLowerCase();
    return allNodes.filter((n) => {
      if (statusFilter === 'ready' && n.status !== 'Ready') return false;
      if (statusFilter === 'notready' && n.status === 'Ready') return false;
      if (statusFilter === 'cordoned' && !n.unschedulable) return false;
      if (roleFilter !== 'all' && !n.roles.includes(roleFilter)) return false;
      if (pressureFilter !== 'all') {
        const pressures = getNodePressures(n);
        if (!pressures.includes(pressureFilter)) return false;
      }
      if (resourceFilter) {
        const hasExt = Boolean(n.extended_allocatable?.[resourceFilter] || n.extended_capacity?.[resourceFilter]);
        if (!hasExt) return false;
      }
      if (!q) return true;
      const labelHit = Object.entries(n.labels ?? {}).some(([k, v]) => `${k}=${v}`.toLowerCase().includes(q));
      const taintHit = (n.taints ?? []).some((ta) => `${ta.key}=${ta.value ?? ''}:${ta.effect}`.toLowerCase().includes(q));
      const extHit = Object.keys(n.extended_allocatable ?? {}).some((k) => k.toLowerCase().includes(q));
      return (
        n.name.toLowerCase().includes(q)
        || n.internal_ip.toLowerCase().includes(q)
        || n.roles.some((r) => r.toLowerCase().includes(q))
        || (n.os_image || '').toLowerCase().includes(q)
        || (n.container_runtime || '').toLowerCase().includes(q)
        || (n.kubelet_version || '').toLowerCase().includes(q)
        || labelHit
        || taintHit
        || extHit
      );
    });
  }, [allNodes, debouncedSearch, statusFilter, roleFilter, pressureFilter, resourceFilter]);

  const sortedNodes = useMemo(() => {
    if (!sort) return filtered;
    const dir = sort.dir === 'asc' ? 1 : -1;
    const getVal = (n: ClusterNode): string | number => {
      switch (sort.key) {
        case 'name': return n.name;
        case 'roles': return n.roles.join(',');
        case 'status': return `${n.status}:${n.unschedulable ? '1' : '0'}`;
        case 'os_image': return n.os_image || '';
        case 'pod_count': return n.pod_count;
        case 'cpu_requested_milli': return calcUsagePercent(n.cpu_requested_milli, n.cpu_allocatable_milli);
        case 'memory_requested_bytes': return calcUsagePercent(n.memory_requested_bytes, n.memory_allocatable_bytes);
        case 'created_at': return n.created_at || '';
        default: return '';
      }
    };
    return [...filtered].sort((a, b) => compareTableSortValues(getVal(a), getVal(b)) * dir);
  }, [filtered, sort]);

  const total = sortedNodes.length;
  const effectivePage = Math.min(page, Math.max(1, Math.ceil(total / pageSize)));
  const pagedNodes = useMemo(
    () => sortedNodes.slice((effectivePage - 1) * pageSize, effectivePage * pageSize),
    [sortedNodes, effectivePage, pageSize],
  );

  const kpi = useMemo(() => {
    const totalCount = allNodes.length;
    const readyCount = allNodes.filter((n) => n.status === 'Ready').length;
    const cordonedCount = allNodes.filter((n) => n.unschedulable).length;
    const pressureCount = allNodes.filter((n) => getNodePressures(n).length > 0).length;
    const podsUsed = allNodes.reduce((s, n) => s + n.pod_count, 0);
    const podsCap = allNodes.reduce((s, n) => s + n.pod_capacity, 0);
    const cpuReq = allNodes.reduce((s, n) => s + n.cpu_requested_milli, 0);
    const cpuLim = allNodes.reduce((s, n) => s + (n.cpu_limit_milli ?? 0), 0);
    const cpuAlloc = allNodes.reduce((s, n) => s + n.cpu_allocatable_milli, 0);
    const memReq = allNodes.reduce((s, n) => s + n.memory_requested_bytes, 0);
    const memLim = allNodes.reduce((s, n) => s + (n.memory_limit_bytes ?? 0), 0);
    const memAlloc = allNodes.reduce((s, n) => s + n.memory_allocatable_bytes, 0);
    return {
      totalCount,
      readyCount,
      cordonedCount,
      pressureCount,
      podsUsed,
      podsCap,
      cpuReq,
      cpuLim,
      cpuAlloc,
      cpuOverPct: calcOversubscriptionPercent(cpuLim, cpuAlloc),
      memReq,
      memLim,
      memAlloc,
      memOverPct: calcOversubscriptionPercent(memLim, memAlloc),
    };
  }, [allNodes]);

  const goNodePods = (nodeName: string) =>
    navigate(`${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(nodeName)}`);

  const handleToggleCordon = async (node: ClusterNode) => {
    if (!selectedClusterId) return;
    try {
      await clustersApi.cordonNode(selectedClusterId, node.name, !node.unschedulable);
      toast.success(
        !node.unschedulable
          ? t('nodes.toast.cordoned', { name: node.name })
          : t('nodes.toast.uncordoned', { name: node.name }),
      );
      setDetailRefreshTick((v) => v + 1);
      await loadNodes();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const handleBatchCordon = async (unschedulable: boolean) => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchBusy(true);
    try {
      const names = Array.from(selectedKeys);
      const results = await Promise.allSettled(
        names.map((name) => clustersApi.cordonNode(selectedClusterId, name, unschedulable)),
      );
      const failed = results.filter((r) => r.status === 'rejected').length;
      const succeeded = results.length - failed;
      if (succeeded > 0) {
        toast.success(
          t(unschedulable ? 'nodes.toast.batchCordoned' : 'nodes.toast.batchUncordoned', {
            defaultValue: unschedulable ? 'Cordoned {{count}} node(s)' : 'Uncordoned {{count}} node(s)',
            count: succeeded,
          }),
        );
      }
      if (failed > 0) {
        toast.error(t('nodes.toast.batchPartialFailed', { defaultValue: '{{count}} node(s) failed to update', count: failed }));
      }
      setSelectedKeys(new Set());
      setDetailRefreshTick((v) => v + 1);
      await loadNodes();
    } finally {
      setBatchBusy(false);
    }
  };

  const columns: K8sColumn<ClusterNode>[] = [
    {
      header: t('clusters.detail.nodeColumns.name'), headClassName: 'w-[180px]', cellClassName: 'overflow-hidden',
      sortKey: 'name', sortValue: (n) => n.name,
      render: (node) => (
        <>
          <button
            type="button"
            className="block max-w-full cursor-pointer text-left font-mono font-medium text-primary hover:text-primary/80 hover:underline"
            onClick={() => setDetailTargetName(node.name)}
          >
            <TruncatedText text={node.name} mono className="font-medium" />
          </button>
          <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{node.internal_ip || '—'} · {node.kubelet_version || '—'}</div>
        </>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.roles'), headClassName: 'w-[100px]',
      sortKey: 'roles', sortValue: (n) => n.roles.join(','),
      render: (n) => <div className="flex flex-wrap gap-1">{n.roles.map((r) => <Badge key={r} variant="secondary" className="text-[10px]">{r}</Badge>)}</div>,
    },
    {
      header: t('clusters.detail.nodeColumns.status'), headClassName: 'w-[104px]',
      sortKey: 'status', sortValue: (n) => `${n.status}:${n.unschedulable ? '1' : '0'}`,
      render: (n) => {
        const pressures = getNodePressures(n);
        return (
          <div className="flex flex-col items-start gap-1">
            <StatusBadge status={n.status === 'Ready' ? 'ready' : 'notready'} dot label={n.status === 'Ready' ? t('clusters.detail.nodeReady') : t('clusters.detail.nodeNotReady')} />
            {n.unschedulable && <Badge variant="outline" className="border-amber-500/50 text-[10px] text-amber-600 dark:text-amber-400">{t('clusters.detail.unschedulable')}</Badge>}
            {pressures.map((p) => (
              <Badge key={p} variant="destructive" className="text-[10px]">{p}</Badge>
            ))}
          </div>
        );
      },
    },
    {
      header: t('nodes.columns.taints'), headClassName: 'w-[136px]', cellClassName: 'overflow-hidden',
      render: (n) => {
        const taints = n.taints ?? [];
        return taints.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : (
          <div className="flex min-w-0 flex-wrap gap-1">
            {taints.slice(0, 2).map((ta, i) => <TruncatedBadge key={`${ta.key}-${i}`} variant="outline" text={`${ta.key}${ta.value ? `=${ta.value}` : ''}:${ta.effect}`} className="font-mono text-[10px] font-normal" />)}
            {taints.length > 2 && <Badge variant="secondary" className="text-[10px]">+{taints.length - 2}</Badge>}
          </div>
        );
      },
    },
    {
      header: t('clusters.detail.nodeColumns.os'), headClassName: 'w-[164px]', cellClassName: 'overflow-hidden text-xs',
      sortKey: 'os_image', sortValue: (n) => n.os_image || '',
      render: (n) => (
        <div className="min-w-0 space-y-0.5">
          <div className="truncate">{n.os_image || '—'}</div>
          <div className="truncate font-mono text-[11px] text-muted-foreground">{n.container_runtime || '—'} · {n.architecture}</div>
        </div>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.pods'), headClassName: 'w-[88px]', cellClassName: 'whitespace-nowrap font-mono text-xs',
      sortKey: 'pod_count', sortValue: (n) => n.pod_count,
      render: (n) => (
        <TooltipProvider delayDuration={150}>
          <Tooltip>
            <TooltipTrigger asChild>
              {canReadWorkloads
                ? <button type="button" className="font-medium text-primary hover:underline" onClick={() => goNodePods(n.name)}>{n.pod_count} / {n.pod_capacity}</button>
                : <span className="cursor-help">{n.pod_count} / {n.pod_capacity}</span>}
            </TooltipTrigger>
            <TooltipContent side="top" align="start" className="w-60 space-y-1.5 p-3 text-xs">
              <div className="font-semibold">{t('nodes.podDensity.title')}</div>
              <div className="space-y-1 font-mono text-[11px]">
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.scheduled')}</span><span className="font-semibold">{n.pod_count}{n.pod_capacity > 0 ? ` (${Math.round((n.pod_count / n.pod_capacity) * 100)}%)` : ''}</span></div>
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.capacity')}</span><span>{n.pod_capacity}</span></div>
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.available')}</span><span>{Math.max(0, n.pod_capacity - n.pod_count)}{n.pod_capacity > 0 ? ` (${Math.round((Math.max(0, n.pod_capacity - n.pod_count) / n.pod_capacity) * 100)}%)` : ''}</span></div>
              </div>
              {canReadWorkloads && <div className="border-t border-background/20 pt-1.5 text-[11px] opacity-75">{t('nodes.podDensity.clickHint')}</div>}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.cpu'), headClassName: 'w-[172px]',
      sortKey: 'cpu_requested_milli', sortValue: (n) => calcUsagePercent(n.cpu_requested_milli, n.cpu_allocatable_milli),
      render: (n) => {
        const overPct = calcOversubscriptionPercent(n.cpu_limit_milli ?? 0, n.cpu_allocatable_milli);
        return (
          <div className="space-y-1">
            <NodeResourceUsageBar kind="cpu" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.cpu_milli : undefined} requestedValue={n.cpu_requested_milli} allocatableValue={n.cpu_allocatable_milli} capacityValue={n.cpu_capacity_milli} />
            {(n.cpu_limit_milli ?? 0) > 0 && (
              <div className={`font-mono text-[10px] ${overPct > 100 ? 'font-semibold text-amber-600 dark:text-amber-400' : 'text-muted-foreground'}`}>
                Lim: {formatCPUMilli(n.cpu_limit_milli ?? 0)} ({overPct}%)
              </div>
            )}
          </div>
        );
      },
    },
    {
      header: t('clusters.detail.nodeColumns.memory'), headClassName: 'w-[172px]',
      sortKey: 'memory_requested_bytes', sortValue: (n) => calcUsagePercent(n.memory_requested_bytes, n.memory_allocatable_bytes),
      render: (n) => {
        const overPct = calcOversubscriptionPercent(n.memory_limit_bytes ?? 0, n.memory_allocatable_bytes);
        return (
          <div className="space-y-1">
            <NodeResourceUsageBar kind="memory" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.memory_bytes : undefined} requestedValue={n.memory_requested_bytes} allocatableValue={n.memory_allocatable_bytes} capacityValue={n.memory_capacity_bytes} />
            {(n.memory_limit_bytes ?? 0) > 0 && (
              <div className={`font-mono text-[10px] ${overPct > 100 ? 'font-semibold text-amber-600 dark:text-amber-400' : 'text-muted-foreground'}`}>
                Lim: {formatBytes(n.memory_limit_bytes ?? 0)} ({overPct}%)
              </div>
            )}
          </div>
        );
      },
    },
    {
      header: t('nodes.columns.extendedAndVolumes', { defaultValue: 'Extended Resources' }), headClassName: 'w-[184px]', cellClassName: 'overflow-hidden',
      render: (n) => (
        <ExtendedResourceCompactCell
          allocatable={n.extended_allocatable}
          requested={n.extended_requested}
          capacity={n.extended_capacity}
          nodeLabels={n.labels}
          volumesAttached={n.volumes_attached?.length ?? 0}
          volumesInUse={n.volumes_in_use?.length ?? 0}
          maxVisible={1}
          singleLine
        />
      ),
    },
    {
      header: t('namespaces.columns.labels'), headClassName: 'w-[168px]', cellClassName: 'overflow-hidden',
      render: (n) => <K8sLabelsCell labels={n.labels} maxVisible={1} />,
    },
    {
      header: t('clusters.detail.nodeColumns.age', { defaultValue: 'Age' }), headClassName: 'w-[152px]', cellClassName: 'whitespace-nowrap font-mono text-[11px] text-muted-foreground tabular-nums',
      sortKey: 'created_at', sortValue: (n) => n.created_at || '',
      render: (n) => formatDateTime(n.created_at),
    },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[64px] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (n) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: n.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailTargetName(n.name)}>{t('nodes.actions.viewDetail')}</ActionMenuItem>
          {canReadWorkloads && <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => goNodePods(n.name)}>{t('nodes.actions.viewPods')}</ActionMenuItem>}
          {canUseAI && selectedClusterId && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => launchAiPrompt(buildNodeDiagnoseLaunch({ clusterId: selectedClusterId, nodeName: n.name, lang: i18n.language }))}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canSSH && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={<SquareTerminal className="h-4 w-4" />} onClick={() => setSshTarget(n)}>{t('nodes.actions.ssh')}</ActionMenuItem>
            </>
          )}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={<Tags className="h-4 w-4" />} onClick={() => setMetaTarget(n)}>{t('nodes.actions.editMeta')}</ActionMenuItem>
              <ActionMenuItem icon={n.unschedulable ? <CheckCircle2 className="h-4 w-4" /> : <Ban className="h-4 w-4" />} onClick={() => void handleToggleCordon(n)}>
                {n.unschedulable ? t('nodes.actions.uncordon') : t('nodes.actions.cordon')}
              </ActionMenuItem>
              <ActionMenuItem className="text-amber-600 focus:text-amber-600 dark:text-amber-400" icon={<LogOut className="h-4 w-4" />} onClick={() => setDrainTarget(n)}>
                {t('nodes.actions.drain')}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('nodes.title')} description={t('nodes.subtitle')}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void loadNodes()} />
            <ClusterOnlySelector clusters={clusters} selectedClusterId={selectedClusterId} onClusterChange={handleClusterChange} onRefresh={() => void loadNodes()} refreshing={loading} ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('common.refresh')} />
          </div>
        )}
      </PageHeader>
      <ErrorNotice error={error} retry={() => void loadNodes()} />

      {clustersLoaded && clusters.length === 0 ? <NoActiveClusterCard /> : (
        <>
          <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
            <Card>
              <CardContent className="flex items-center justify-between gap-2 px-3.5 py-2.5">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                    <span>{t('clusters.stats.totalNodes')}</span>
                    <span className="tabular-nums">· {t('clusters.detail.unschedulable')}: {kpi.cordonedCount}</span>
                    {kpi.pressureCount > 0 && <span className="text-destructive">· Pressure: {kpi.pressureCount}</span>}
                  </div>
                  <div className="mt-0.5 text-lg font-semibold leading-tight tabular-nums">{kpi.readyCount} <span className="text-xs font-normal text-muted-foreground">/ {kpi.totalCount}</span></div>
                </div>
                <Server className="h-4 w-4 shrink-0 text-emerald-500" />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="flex items-center justify-between gap-2 px-3.5 py-2.5">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                    <span>{t('clusters.detail.nodeColumns.pods')}</span>
                    <span className="tabular-nums">· {calcUsagePercent(kpi.podsUsed, kpi.podsCap)}%</span>
                  </div>
                  <div className="mt-0.5 text-lg font-semibold leading-tight tabular-nums">{kpi.podsUsed} <span className="text-xs font-normal text-muted-foreground">/ {kpi.podsCap}</span></div>
                </div>
                <Activity className="h-4 w-4 shrink-0 text-blue-500" />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="flex items-center justify-between gap-2 px-3.5 py-2.5">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                    <span>{t('nodes.detail.cpu')}</span>
                    <span className="truncate tabular-nums">· Lim {formatCPUMilli(kpi.cpuLim)} ({kpi.cpuOverPct}%)</span>
                  </div>
                  <div className="mt-0.5 text-base font-semibold leading-tight tabular-nums">{formatCPUMilli(kpi.cpuReq)} <span className="text-xs font-normal text-muted-foreground">/ {formatCPUMilli(kpi.cpuAlloc)}</span></div>
                </div>
                <Cpu className="h-4 w-4 shrink-0 text-indigo-500" />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="flex items-center justify-between gap-2 px-3.5 py-2.5">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                    <span>{t('nodes.detail.memory')}</span>
                    <span className="truncate tabular-nums">· Lim {formatBytes(kpi.memLim)} ({kpi.memOverPct}%)</span>
                  </div>
                  <div className="mt-0.5 text-base font-semibold leading-tight tabular-nums">{formatBytes(kpi.memReq)} <span className="text-xs font-normal text-muted-foreground">/ {formatBytes(kpi.memAlloc)}</span></div>
                </div>
                <HardDrive className="h-4 w-4 shrink-0 text-amber-500" />
              </CardContent>
            </Card>
          </div>

          <ExtendedResourceSummaryStrip
            items={extendedSummary}
            activeKey={resourceFilter}
            onSelectKey={(k) => { setResourceFilter(k); setPage(1); setSelectedKeys(new Set()); }}
          />

          <Card className="overflow-hidden">
            <div className="flex flex-wrap items-center gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
              <SearchInput
                value={search}
                onChange={(v) => { setSearch(v); setPage(1); setSelectedKeys(new Set()); }}
                placeholder={t('nodes.searchPlaceholder')}
                className="min-w-[220px] flex-1"
              />
              <SelectFilter
                value={statusFilter}
                onChange={(v) => { setStatusFilter(v); setPage(1); setSelectedKeys(new Set()); }}
                ariaLabel={t('clusters.allStatuses')}
                width="w-36"
                options={[
                  { value: 'all', label: t('clusters.allStatuses') },
                  { value: 'ready', label: t('clusters.detail.nodeReady') },
                  { value: 'notready', label: t('clusters.detail.nodeNotReady') },
                  { value: 'cordoned', label: t('clusters.detail.unschedulable') },
                ]}
              />
              <SelectFilter
                value={roleFilter}
                onChange={(v) => { setRoleFilter(v); setPage(1); setSelectedKeys(new Set()); }}
                ariaLabel={t('nodes.detail.role')}
                width="w-36"
                options={[
                  { value: 'all', label: t('nodes.filters.allRoles', { defaultValue: 'All Roles' }) },
                  ...availableRoles.map((r) => ({ value: r, label: r })),
                ]}
              />
              <SelectFilter
                value={pressureFilter}
                onChange={(v) => { setPressureFilter(v); setPage(1); setSelectedKeys(new Set()); }}
                ariaLabel={t('nodes.filters.pressure', { defaultValue: 'Pressure' })}
                width="w-44"
                options={[
                  { value: 'all', label: t('nodes.filters.allPressures', { defaultValue: 'All Pressures' }) },
                  { value: 'MemoryPressure', label: 'MemoryPressure' },
                  { value: 'DiskPressure', label: 'DiskPressure' },
                  { value: 'PIDPressure', label: 'PIDPressure' },
                  { value: 'NetworkUnavailable', label: 'NetworkUnavailable' },
                ]}
              />
              <div className="ml-auto inline-flex items-center gap-0.5 rounded-lg border border-border/80 bg-[hsl(var(--ui-segment-bg))] p-0.5">
                <button
                  type="button"
                  onClick={() => setViewMode('table')}
                  aria-label={t('precisionBento.tableView')}
                  aria-pressed={viewMode === 'table'}
                  className={`inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors ${viewMode === 'table' ? 'bg-card text-primary shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  <List className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">{t('precisionBento.tableView')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setViewMode('blades')}
                  aria-label={t('precisionBento.bladeView')}
                  aria-pressed={viewMode === 'blades'}
                  className={`inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors ${viewMode === 'blades' ? 'bg-card text-primary shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  <LayoutGrid className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">{t('precisionBento.bladeView')}</span>
                </button>
              </div>
            </div>

            {canWrite && selectedKeys.size > 0 && (
              <div className="border-b px-4 py-2">
                <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                  <Button type="button" size="sm" variant="outline" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchCordon(true)}>
                    <Ban className="mr-1 h-3.5 w-3.5" />{t('nodes.actions.cordon')}
                  </Button>
                  <Button type="button" size="sm" variant="outline" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchCordon(false)}>
                    <CheckCircle2 className="mr-1 h-3.5 w-3.5" />{t('nodes.actions.uncordon')}
                  </Button>
                </BatchActionBar>
              </div>
            )}

            {viewMode === 'blades' ? (
              <div className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-2">
                {pagedNodes.map((n) => {
                  const ready = n.status.toLowerCase() === 'ready';
                  const live = nodeMetrics?.available ? nodeMetrics.items[n.name] : undefined;
                  const cpuUsedPct = live ? calcUsagePercent(live.cpu_milli, n.cpu_allocatable_milli) : calcUsagePercent(n.cpu_requested_milli, n.cpu_allocatable_milli);
                  const cpuReqPct = calcUsagePercent(n.cpu_requested_milli, n.cpu_allocatable_milli);
                  const cpuLimPct = calcOversubscriptionPercent(n.cpu_limit_milli ?? 0, n.cpu_allocatable_milli);
                  const memUsedPct = live ? calcUsagePercent(live.memory_bytes, n.memory_allocatable_bytes) : calcUsagePercent(n.memory_requested_bytes, n.memory_allocatable_bytes);
                  const memReqPct = calcUsagePercent(n.memory_requested_bytes, n.memory_allocatable_bytes);
                  const memLimPct = calcOversubscriptionPercent(n.memory_limit_bytes ?? 0, n.memory_allocatable_bytes);
                  const extItems = buildExtendedAllocations(
                    { capacity: n.extended_capacity, allocatable: n.extended_allocatable, requested: n.extended_requested, nodeLabels: n.labels },
                    resourceCatalog,
                    i18n.language,
                  );

                  return (
                    <div key={n.name} className="flex flex-col overflow-hidden rounded-xl border border-border bg-card">
                      <div className="space-y-4 p-5">
                        <div className="flex items-start justify-between gap-3">
                          <div className="min-w-0">
                            <div className="flex flex-wrap items-center gap-2">
                              <button type="button" onClick={() => setDetailTargetName(n.name)} className="cursor-pointer truncate font-mono text-[15px] font-semibold text-primary hover:text-primary/80 hover:underline">
                                {n.name}
                              </button>
                              {n.roles.map((r) => (
                                <Badge key={r} variant="secondary" className="font-mono text-[10px] font-normal">{r}</Badge>
                              ))}
                            </div>
                            <div className="mt-1 truncate font-mono text-[11px] text-muted-foreground">
                              {n.internal_ip || '—'} · {n.kubelet_version || '—'} · {n.os_image || n.operating_system || '—'}
                            </div>
                          </div>
                          <div className="shrink-0 text-right">
                            <StatusBadge status={ready ? 'ready' : 'notready'} dot label={ready ? t('clusters.detail.nodeReady') : t('clusters.detail.nodeNotReady')} />
                            <div className="mt-1 font-mono text-[11px] text-muted-foreground">
                              {n.pod_count} / {n.pod_capacity} Pods
                            </div>
                          </div>
                        </div>

                        <div className="space-y-3">
                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <span className="font-medium text-foreground">
                                CPU <span className="font-mono font-normal text-muted-foreground">· {live ? formatCPUMilli(live.cpu_milli) : formatCPUMilli(n.cpu_requested_milli)} / {formatCPUMilli(n.cpu_allocatable_milli)}</span>
                              </span>
                              <span className="font-mono text-[11px] text-muted-foreground">Req {cpuReqPct}% / Lim {cpuLimPct}%</span>
                            </div>
                            <div className="relative h-2 w-full overflow-hidden rounded-full bg-muted">
                              <div className="h-full rounded-full bg-blue-600 dark:bg-sky-400" style={{ width: `${Math.min(100, cpuUsedPct)}%` }} />
                              <span className="absolute inset-y-0 w-0.5 bg-foreground/50" style={{ left: `${Math.min(99, cpuReqPct)}%` }} />
                            </div>
                          </div>

                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <span className="font-medium text-foreground">
                                Memory <span className="font-mono font-normal text-muted-foreground">· {live ? formatBytes(live.memory_bytes) : formatBytes(n.memory_requested_bytes)} / {formatBytes(n.memory_allocatable_bytes)}</span>
                              </span>
                              <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                                <span>Req {memReqPct}%</span>
                                {memLimPct > 100 ? (
                                  <span className="rounded border border-status-warning-border bg-status-warning-subtle px-1.5 py-0.5 text-[10px] font-medium text-status-warning">
                                    Lim {memLimPct}%
                                  </span>
                                ) : (
                                  <span>/ Lim {memLimPct}%</span>
                                )}
                              </span>
                            </div>
                            <div className="relative h-2 w-full overflow-hidden rounded-full bg-muted">
                              <div className="h-full rounded-full bg-blue-600/80 dark:bg-sky-400/80" style={{ width: `${Math.min(100, memUsedPct)}%` }} />
                              <span className="absolute inset-y-0 w-0.5 bg-amber-500" style={{ left: `${Math.min(99, memReqPct)}%` }} />
                            </div>
                          </div>
                        </div>

                        {extItems.length > 0 ? (
                          <div className="space-y-2 rounded-lg border border-violet-500/20 bg-violet-500/[0.04] p-3">
                            <div className="flex items-center gap-1.5 text-[11px] font-medium text-violet-700 dark:text-violet-300">
                              <Cpu className="h-3.5 w-3.5" />
                              <span>{t('precisionBento.acceleratorMatrix')}</span>
                            </div>
                            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                              {extItems.slice(0, 4).map((ext) => {
                                const totalNum = parseK8sQuantity(ext.allocatable || ext.capacity) ?? 0;
                                const reqNum = parseK8sQuantity(ext.requested) ?? 0;
                                const showSlots = totalNum > 0 && totalNum <= 4 && Number.isInteger(totalNum) && ext.resolved.definition.category === 'accelerator';
                                if (showSlots) {
                                  return Array.from({ length: totalNum }, (_, idx) => (
                                    <div key={`${ext.key}-${idx}`} className="rounded-lg border border-border/80 bg-card px-3 py-2">
                                      <div className="flex items-center justify-between gap-2">
                                        <span className="font-mono text-xs font-semibold text-foreground">{ext.resolved.shortName}-{idx}</span>
                                        <span className={`h-2 w-2 rounded-full ${idx < reqNum ? 'bg-violet-500' : 'bg-muted-foreground/30'}`} />
                                      </div>
                                      <div className="mt-0.5 truncate text-[11px] text-muted-foreground">{ext.resolved.hardwareModel || ext.resolved.displayName}</div>
                                      <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-muted">
                                        <div className="h-full rounded-full bg-violet-500" style={{ width: idx < reqNum ? '100%' : '0%' }} />
                                      </div>
                                    </div>
                                  ));
                                }
                                return (
                                  <div key={ext.key} className="rounded-lg border border-border/80 bg-card px-3 py-2">
                                    <div className="flex items-center justify-between gap-2 text-xs">
                                      <span className="font-mono font-medium text-foreground">{ext.resolved.shortName}</span>
                                      <span className="font-mono text-[11px] text-muted-foreground">
                                        {formatExtendedQuantity(ext.requested, ext.resolved.definition.value_format, ext.resolved.definition.unit)} / {formatExtendedQuantity(ext.allocatable || ext.capacity, ext.resolved.definition.value_format, ext.resolved.definition.unit)}
                                      </span>
                                    </div>
                                    <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-muted">
                                      <div className="h-full rounded-full bg-violet-500" style={{ width: `${Math.min(100, ext.percent)}%` }} />
                                    </div>
                                  </div>
                                );
                              })}
                            </div>
                          </div>
                        ) : (
                          <div className="rounded-lg border border-dashed border-border/80 bg-muted/20 px-3 py-3 text-xs text-muted-foreground">
                            <div>{t('precisionBento.noGpuNode')}</div>
                            <div className="mt-1.5 flex flex-wrap gap-1.5">
                              {n.container_runtime && <Badge variant="outline" className="font-mono text-[10px] font-normal">{n.container_runtime}</Badge>}
                              {n.architecture && <Badge variant="outline" className="font-mono text-[10px] font-normal">{n.architecture}</Badge>}
                            </div>
                          </div>
                        )}
                      </div>

                      <div className="mt-auto flex items-center gap-4 border-t border-border/70 px-5 py-2.5 text-xs text-muted-foreground">
                        <button type="button" onClick={() => setDetailTargetName(n.name)} className="hover:text-foreground">{t('precisionBento.viewMetrics')}</button>
                        {canReadWorkloads && (
                          <button type="button" onClick={() => goNodePods(n.name)} className="hover:text-foreground">Pods</button>
                        )}
                        {canSSH && (
                          <button type="button" onClick={() => setSshTarget(n)} className="hover:text-foreground">{t('precisionBento.openSsh')}</button>
                        )}
                        {canWrite && (
                          <button type="button" onClick={() => setDrainTarget(n)} className="ml-auto hover:text-status-danger">{t('precisionBento.drainNode')}</button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            ) : (
              <K8sDataTable
                columns={columns}
                items={pagedNodes}
                rowKey={(n) => n.name}
                loading={loading}
                minWidth="min-w-[1656px] table-fixed"
                sort={sort}
                onSortChange={(next) => { setSort(next); setPage(1); }}
                selectable={canWrite}
                selectedKeys={selectedKeys}
                onSelectionChange={setSelectedKeys}
                emptyIcon={<Server className="h-6 w-6 text-muted-foreground" />}
                emptyTitle={t('nodes.emptyTitle')}
                emptyDescription={t('nodes.emptyDescription')}
              />
            )}
            {total > 0 && (
              <ServerPaginationBar
                page={effectivePage}
                pageSize={pageSize}
                total={total}
                onPageChange={(p) => { setPage(p); setSelectedKeys(new Set()); }}
                onPageSizeChange={(n) => { setPageSize(n); setPage(1); setSelectedKeys(new Set()); }}
                className="bg-background px-5"
              />
            )}
          </Card>
        </>
      )}

      <NodeDrainDialog
        open={Boolean(drainTarget)}
        clusterId={selectedClusterId}
        node={drainTarget}
        onOpenChange={(o) => { if (!o) setDrainTarget(null); }}
        onCompleted={() => { setDetailRefreshTick((v) => v + 1); void loadNodes(); }}
        onNavigateToTasks={() => navigate(ROUTE_PATHS.TASKS)}
      />

      <NodeMetaDialog
        open={Boolean(metaTarget)}
        clusterId={selectedClusterId}
        node={metaTarget}
        onOpenChange={(o) => { if (!o) setMetaTarget(null); }}
        onSaved={() => { setDetailRefreshTick((v) => v + 1); void loadNodes(); }}
      />

      <NodeDetailSheet
        open={Boolean(detailTargetName)}
        clusterId={selectedClusterId}
        nodeName={detailTargetName}
        liveMetric={detailTargetName && nodeMetrics?.available ? nodeMetrics.items[detailTargetName] : undefined}
        refreshTick={detailRefreshTick}
        onOpenChange={(o) => { if (!o) setDetailTargetName(null); }}
        onOpenPodsPage={canReadWorkloads ? goNodePods : undefined}
        onToggleCordon={canWrite ? handleToggleCordon : undefined}
        onEditMeta={canWrite ? setMetaTarget : undefined}
        onOpenSsh={canSSH ? (n) => setSshTarget(n) : undefined}
        onDrain={canWrite ? setDrainTarget : undefined}
        onUpdated={() => { setDetailRefreshTick((v) => v + 1); void loadNodes(); }}
      />

      <NodeWebSshSheet open={Boolean(sshTarget)} clusterId={selectedClusterId} node={sshTarget} onOpenChange={(o) => { if (!o) setSshTarget(null); }} />
    </div>
  );
}
