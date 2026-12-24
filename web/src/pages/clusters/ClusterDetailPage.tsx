import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Activity, AlertTriangle, ArrowLeft, Ban, Box, Boxes, CheckCircle2, Cpu, Eye, FileCode2,
  FolderGit2, HardDrive, ListChecks, LogOut, RefreshCw, Server, ShieldAlert, Sparkles, SquareTerminal, Tags, XCircle,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  clustersApi, type Cluster, type ClusterDiagnostics, type ClusterNode,
} from '@/api/modules/clusters';
import { tasksApi } from '@/api/modules/tasks';
import { k8sResourcesApi, type K8sEventItem, type NodeMetricsSnapshot } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ALL_NAMESPACES, invalidateClusterContextCache } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { buildClusterDiagnoseLaunch, buildNodeDiagnoseLaunch } from '@/lib/ai-diagnose';
import {
  calcOversubscriptionPercent, calcUsagePercent, formatBytes, formatCPUMilli,
  formatDateTime, progressVariantForPercent,
} from '@/lib/format';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { K8sLabelsCell } from '@/components/clusters/K8sLabelsCell';
import { ClusterEnvBadge, NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { ExtendedResourceMatrix, ExtendedResourceSummaryStrip } from '@/components/clusters/ExtendedResourceWidgets';
import { buildExtendedAllocations } from '@/lib/extended-resources';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { EventsListPanel, K8sDataTable, SearchInput, SelectFilter, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { ErrorNotice } from '@/components/rbac/shared';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ClusterActionMenu, ClusterDeleteDialog, ClusterEditDialog, ClusterImportSheet, NodeDetailSheet } from '@/components/resource-actions';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { NodeDrainDialog, NodeMetaDialog } from '@/components/resource-actions/NodeDetailSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';

function diagStatusVariant(status: string): string {
  const lower = (status || '').toLowerCase();
  if (lower === 'ok' || lower === 'healthy' || lower === 'ready' || lower === 'pass' || lower === 'installed') return 'ready';
  if (lower === 'warn' || lower === 'warning' || lower === 'degraded' || lower === 'skipped' || lower === 'unknown') return 'warning';
  return 'error';
}

export default function ClusterDetailPage() {
  const { clusterId = '' } = useParams<{ clusterId: string }>();
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canSSH = can(identity, 'nodes.ssh');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canApplyYaml = can(identity, 'workloads.write') || can(identity, 'resources.write') || can(identity, 'clusters.write') || can(identity, 'namespaces.write') || can(identity, 'resources.secrets.write');
  const canUseAI = can(identity, 'ai.use');

  const [activeTab, setActiveTab] = useState('overview');
  const [syncing, setSyncing] = useState(false);
  const [asyncSyncing, setAsyncSyncing] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [credOpen, setCredOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [applyYamlOpen, setApplyYamlOpen] = useState(false);

  const [detailNodeName, setDetailNodeName] = useState<string | null>(null);
  const [drainTarget, setDrainTarget] = useState<ClusterNode | null>(null);
  const [metaTarget, setMetaTarget] = useState<ClusterNode | null>(null);
  const [sshTarget, setSshTarget] = useState<ClusterNode | null>(null);

  const [eventsPage, setEventsPage] = useState(1);
  const [eventsPageSize, setEventsPageSize] = useState(20);
  const [eventsType, setEventsType] = useState('all');
  const [eventsKind, setEventsKind] = useState('all');
  const [eventsSearch, setEventsSearch] = useState('');
  const debouncedEventsSearch = useDebouncedValue(eventsSearch, 250);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsTotal, setEventsTotal] = useState(0);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [eventsError, setEventsError] = useState<Error | null>(null);

  const fetcher = useCallback(async () => {
    const [cluster, listRes] = await Promise.all([
      clustersApi.get(clusterId),
      clustersApi.list({ page: 1, page_size: 100 }),
    ]);
    const empty: NodeMetricsSnapshot = { available: false, items: {} };
    let nodes: ClusterNode[] = [];
    let nodesError: Error | null = null;
    let nodeMetrics: NodeMetricsSnapshot = empty;
    let diagnostics: ClusterDiagnostics | null = null;

    if (cluster.enabled) {
      const [nodesRes, metricsRes, diagRes] = await Promise.allSettled([
        clustersApi.listNodes(clusterId),
        k8sResourcesApi.getNodeMetrics(clusterId),
        clustersApi.getDiagnostics(clusterId),
      ]);
      if (nodesRes.status === 'fulfilled') {
        nodes = nodesRes.value;
      } else {
        nodesError = nodesRes.reason instanceof Error ? nodesRes.reason : new Error(String(nodesRes.reason));
      }
      if (metricsRes.status === 'fulfilled') nodeMetrics = metricsRes.value;
      if (diagRes.status === 'fulfilled') diagnostics = diagRes.value;
    }

    return { cluster, allClusters: listRes.items, nodes, nodesError, nodeMetrics, diagnostics };
  }, [clusterId]);

  const { data, loading, error, refetch } = useFetchData(fetcher, { requestKey: clusterId });
  const cluster = data?.cluster ?? null;
  const allClusters = data?.allClusters ?? [];
  const nodes = data?.nodes ?? [];
  const nodesError = data?.nodesError ?? null;
  const nodeMetrics = data?.nodeMetrics;
  const diagnostics = data?.diagnostics ?? null;

  const loadClusterEvents = useCallback(async () => {
    if (!cluster?.enabled) return;
    setEventsLoading(true);
    setEventsError(null);
    try {
      const res = await clustersApi.listClusterEvents(clusterId, {
        page: eventsPage,
        page_size: eventsPageSize,
        type: eventsType === 'all' ? undefined : eventsType,
        involved_kind: eventsKind === 'all' ? undefined : eventsKind,
        search: debouncedEventsSearch.trim() || undefined,
      });
      setEvents(res.items ?? []);
      setEventsTotal(res.total ?? 0);
    } catch (err) {
      setEventsError(err instanceof Error ? err : new Error(String(err)));
    } finally {
      setEventsLoading(false);
    }
  }, [cluster?.enabled, clusterId, eventsPage, eventsPageSize, eventsType, eventsKind, debouncedEventsSearch]);

  useEffect(() => {
    if (activeTab !== 'events' || !cluster?.enabled) return;
    let active = true;
    queueMicrotask(() => {
      if (active) void loadClusterEvents();
    });
    return () => { active = false; };
  }, [activeTab, cluster?.enabled, loadClusterEvents]);

  const handleSync = async () => {
    if (!cluster) return;
    setSyncing(true);
    try {
      const synced = await clustersApi.sync(cluster.id);
      invalidateClusterContextCache();
      if (!synced.enabled || synced.status === 'unreachable') {
        toast.error(synced.status_message || t('clusters.toast.syncUnreachable', { defaultValue: 'Cluster is unreachable during sync' }));
      } else if (synced.status === 'degraded') {
        toast.warning(synced.status_message || t('clusters.toast.syncDegraded', { defaultValue: 'Cluster synchronized with degraded health' }));
      } else {
        toast.success(t('clusters.toast.synced'));
      }
      await refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally { setSyncing(false); }
  };

  const handleAsyncSync = async () => {
    if (!cluster) return;
    setAsyncSyncing(true);
    try {
      const task = await tasksApi.submitClusterSync(cluster.id);
      toast.success(
        t('clusters.toast.asyncSyncSubmitted', { defaultValue: 'Async cluster sync task submitted ({{taskId}})', taskId: task.task_id }),
        {
          action: {
            label: t('k8sResources.applyYaml.viewTask', { defaultValue: 'View in Task Center' }),
            onClick: () => navigate(ROUTE_PATHS.TASKS),
          },
        },
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setAsyncSyncing(false);
    }
  };

  const handleToggleCordon = async (node: ClusterNode) => {
    if (!cluster) return;
    try {
      await clustersApi.cordonNode(cluster.id, node.name, !node.unschedulable);
      toast.success(
        !node.unschedulable
          ? t('nodes.toast.cordoned', { name: node.name })
          : t('nodes.toast.uncordoned', { name: node.name }),
      );
      await refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const resourceCatalog = useResourceCatalog();

  const extendedResources = useMemo(() => {
    if (!diagnostics) return [];
    return buildExtendedAllocations(
      {
        capacity: diagnostics.extended_capacity,
        allocatable: diagnostics.extended_allocatable,
        requested: diagnostics.extended_requested,
      },
      resourceCatalog,
      i18n.language,
    );
  }, [diagnostics, resourceCatalog, i18n.language]);

  if (loading && !cluster) return <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  if (error || !cluster) {
    return (
      <div className="space-y-4">
        <Button variant="ghost" size="sm" asChild>
          <Link to={ROUTE_PATHS.CLUSTERS}><ArrowLeft className="mr-1.5 h-4 w-4" />{t('clusters.detail.backToList')}</Link>
        </Button>
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">{error?.message || t('notFound.description')}</div>
      </div>
    );
  }

  const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
  const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
  const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);
  const cpuLivePct = diagnostics?.metrics_available
    ? calcUsagePercent(diagnostics.cpu_used_milli, diagnostics.cpu_allocatable_milli || cluster.cpu_allocatable_milli)
    : null;
  const memLivePct = diagnostics?.metrics_available
    ? calcUsagePercent(diagnostics.memory_used_bytes, diagnostics.memory_allocatable_bytes || cluster.memory_allocatable_bytes)
    : null;
  const cpuOverPct = diagnostics
    ? calcOversubscriptionPercent(diagnostics.cpu_limit_milli, diagnostics.cpu_allocatable_milli || cluster.cpu_allocatable_milli)
    : 0;
  const memOverPct = diagnostics
    ? calcOversubscriptionPercent(diagnostics.memory_limit_bytes, diagnostics.memory_allocatable_bytes || cluster.memory_allocatable_bytes)
    : 0;

  const kpis: { label: string; value: ReactNode; footer: ReactNode; icon: ReactNode; iconBg: string }[] = [
    {
      label: t('clusters.columns.nodes'),
      value: <p className="mt-2 text-2xl font-bold tabular-nums">{cluster.node_ready_count} <span className="text-base font-medium text-muted-foreground">/ {cluster.node_count}</span></p>,
      footer: (
        <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          <span className="font-mono">{t('clusters.columns.version')}: {cluster.kubernetes_version || '—'}</span>
          {diagnostics && diagnostics.unready_node_count > 0 && (
            <Badge variant="destructive" className="text-[10px]">
              {t('clusters.detail.unreadyNodes', { defaultValue: 'Unready: {{count}}', count: diagnostics.unready_node_count })}
            </Badge>
          )}
          {diagnostics && diagnostics.cordoned_node_count > 0 && (
            <Badge variant="outline" className="border-amber-500/50 text-[10px] text-amber-600 dark:text-amber-400">
              {t('clusters.detail.cordonedNodes', { defaultValue: 'Cordoned: {{count}}', count: diagnostics.cordoned_node_count })}
            </Badge>
          )}
        </div>
      ),
      icon: <Activity className="size-4" />, iconBg: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
    },
    {
      label: t('clusters.detail.podsCount'),
      value: (
        <p className="mt-2 text-2xl font-bold tabular-nums">
          {diagnostics ? diagnostics.pod_count : cluster.pod_count}
          {diagnostics && diagnostics.pod_capacity > 0 && (
            <span className="text-base font-medium text-muted-foreground"> / {diagnostics.pod_capacity}</span>
          )}
        </p>
      ),
      footer: (
        <div className="mt-2 space-y-1 text-xs text-muted-foreground tabular-nums">
          <div>
            {t('clusters.detail.namespacesCount')}:{' '}
            {canReadNamespaces && cluster.enabled
              ? <Link to={`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`} className="font-medium text-primary hover:underline">{cluster.namespace_count}</Link>
              : cluster.namespace_count}
          </div>
          {diagnostics && Object.keys(diagnostics.pod_phase_counts ?? {}).length > 0 && (
            <div className="flex flex-wrap gap-1">
              {Object.entries(diagnostics.pod_phase_counts).map(([phase, count]) => (
                <Badge key={phase} variant="secondary" className="font-mono text-[10px]">
                  {phase}: {count}
                </Badge>
              ))}
            </div>
          )}
        </div>
      ),
      icon: <Boxes className="size-4" />, iconBg: 'bg-blue-500/10 text-blue-600 dark:text-blue-400',
    },
    {
      label: t('clusters.columns.cpu'),
      value: (
        <p className="mt-2 truncate text-lg font-semibold tabular-nums">
          {diagnostics?.metrics_available
            ? `${formatCPUMilli(diagnostics.cpu_used_milli)} (${cpuLivePct}%)`
            : `${formatCPUMilli(cluster.cpu_requested_milli)} / ${formatCPUMilli(cluster.cpu_allocatable_milli)}`}
        </p>
      ),
      footer: (
        <div className="mt-2 space-y-1">
          <Progress value={cpuLivePct ?? cpuPct} variant={progressVariantForPercent(cpuLivePct ?? cpuPct)} className="h-1.5" />
          <div className="flex flex-wrap justify-between gap-1 font-mono text-[11px] text-muted-foreground">
            <span>Req: {formatCPUMilli(cluster.cpu_requested_milli)} ({cpuPct}%)</span>
            {diagnostics && diagnostics.cpu_limit_milli > 0 && (
              <span className={cpuOverPct > 100 ? 'font-semibold text-amber-600 dark:text-amber-400' : ''}>
                Lim: {cpuOverPct}%
              </span>
            )}
          </div>
        </div>
      ),
      icon: <Cpu className="size-4" />, iconBg: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400',
    },
    {
      label: t('clusters.columns.memory'),
      value: (
        <p className="mt-2 truncate text-lg font-semibold tabular-nums">
          {diagnostics?.metrics_available
            ? `${formatBytes(diagnostics.memory_used_bytes)} (${memLivePct}%)`
            : `${formatBytes(cluster.memory_requested_bytes)} / ${formatBytes(cluster.memory_allocatable_bytes)}`}
        </p>
      ),
      footer: (
        <div className="mt-2 space-y-1">
          <Progress value={memLivePct ?? memPct} variant={progressVariantForPercent(memLivePct ?? memPct)} className="h-1.5" />
          <div className="flex flex-wrap justify-between gap-1 font-mono text-[11px] text-muted-foreground">
            <span>Req: {formatBytes(cluster.memory_requested_bytes)} ({memPct}%)</span>
            {diagnostics && diagnostics.memory_limit_bytes > 0 && (
              <span className={memOverPct > 100 ? 'font-semibold text-amber-600 dark:text-amber-400' : ''}>
                Lim: {memOverPct}%
              </span>
            )}
          </div>
        </div>
      ),
      icon: <HardDrive className="size-4" />, iconBg: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    },
  ];

  const metaItems: { label: ReactNode; value: ReactNode; cls?: string }[] = [
    { label: t('clusters.detail.apiServer'), value: cluster.api_server_url, cls: 'font-mono text-xs break-all' },
    { label: <LabelWithTooltip label={t('clusters.detail.clusterUid')} tooltip={t('clusters.detail.clusterUidHelp')} />, value: cluster.cluster_uid || '—', cls: 'font-mono text-xs' },
    {
      label: t('clusters.detail.connectionMode'),
      value: cluster.connection_mode === 'agent'
        ? t('clusters.detail.modeAgent', { defaultValue: 'Agent Tunnel' })
        : t('clusters.detail.modeDirect'),
    },
    { label: t('clusters.form.region'), value: cluster.region || '—' },
    { label: t('clusters.form.proxyUrl'), value: cluster.proxy_url || '—', cls: 'font-mono text-xs break-all' },
    { label: t('clusters.detail.tlsMode'), value: cluster.insecure_skip_tls_verify ? t('clusters.detail.tlsInsecure') : t('clusters.detail.tlsStandard') },
    { label: t('clusters.detail.latency'), value: cluster.api_latency_ms > 0 ? `${cluster.api_latency_ms} ms` : '—' },
    { label: t('clusters.columns.lastSynced'), value: formatDateTime(cluster.last_synced_at) },
    { label: t('clusters.detail.createdAt'), value: formatDateTime(cluster.created_at) },
  ];

  const nodeCols: K8sColumn<ClusterNode>[] = [
    {
      header: <LabelWithTooltip label={t('clusters.detail.nodeColumns.name')} tooltip={t('clusters.detail.nodeColumns.nameHelp')} />,
      render: (n) => (
        <>
          <button
            type="button"
            className="cursor-pointer text-left font-mono font-medium text-primary hover:text-primary/80 hover:underline"
            onClick={() => setDetailNodeName(n.name)}
          >
            {n.name}
          </button>
          <div className="font-mono text-xs text-muted-foreground">{n.internal_ip || '—'}</div>
        </>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.roles'),
      sortKey: 'roles', sortValue: (n) => n.roles.join(','),
      render: (n) => <div className="flex flex-wrap gap-1">{n.roles.map((r) => <Badge key={r} variant="secondary" className="text-[11px]">{r}</Badge>)}</div>,
    },
    {
      header: t('clusters.detail.nodeColumns.status'),
      sortKey: 'status', sortValue: (n) => n.status,
      render: (n) => (
        <div className="flex flex-col items-start gap-1">
          <StatusBadge status={n.status === 'Ready' ? 'ready' : 'notready'} dot label={n.status === 'Ready' ? t('clusters.detail.nodeReady') : t('clusters.detail.nodeNotReady')} />
          {n.unschedulable && <span className="text-[11px] text-amber-600">{t('clusters.detail.unschedulable')}</span>}
        </div>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.version'), cellClassName: 'text-xs',
      sortKey: 'kubelet_version', sortValue: (n) => n.kubelet_version || '',
      render: (n) => (<><div className="font-mono">{n.kubelet_version || '—'}</div><div className="text-muted-foreground">{n.container_runtime || '—'}</div></>),
    },
    {
      header: t('clusters.detail.nodeColumns.os'), cellClassName: 'text-xs',
      sortKey: 'os_image', sortValue: (n) => n.os_image || '',
      render: (n) => (<><div>{n.os_image || '—'}</div><div className="font-mono text-muted-foreground">{n.kernel_version || '—'} · {n.architecture}</div></>),
    },
    {
      header: t('clusters.detail.nodeColumns.pods'), cellClassName: 'text-xs font-mono',
      sortKey: 'pod_count', sortValue: (n) => n.pod_count,
      render: (n) => `${n.pod_count} / ${n.pod_capacity}`,
    },
    {
      header: <LabelWithTooltip label={t('clusters.detail.nodeColumns.cpu')} tooltip={t('clusters.columns.cpuHelp')} />, cellClassName: 'w-44',
      render: (n) => <NodeResourceUsageBar kind="cpu" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.cpu_milli : undefined} requestedValue={n.cpu_requested_milli} allocatableValue={n.cpu_allocatable_milli} capacityValue={n.cpu_capacity_milli} />,
    },
    {
      header: <LabelWithTooltip label={t('clusters.detail.nodeColumns.memory')} tooltip={t('clusters.columns.memoryHelp')} />, cellClassName: 'w-44',
      render: (n) => <NodeResourceUsageBar kind="memory" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.memory_bytes : undefined} requestedValue={n.memory_requested_bytes} allocatableValue={n.memory_allocatable_bytes} capacityValue={n.memory_capacity_bytes} />,
    },
    {
      header: t('namespaces.columns.labels'), headClassName: 'w-[190px]', cellClassName: 'max-w-[200px] overflow-hidden',
      render: (n) => <K8sLabelsCell labels={n.labels} maxVisible={2} />,
    },
    {
      header: t('clusters.detail.nodeColumns.age', { defaultValue: 'Age' }), headClassName: 'w-[156px]', cellClassName: 'whitespace-nowrap font-mono text-xs text-muted-foreground tabular-nums',
      sortKey: 'created_at', sortValue: (n) => n.created_at || '',
      render: (n) => formatDateTime(n.created_at),
    },
    {
      header: t('workloads.columns.actions'), headClassName: 'pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (n) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: n.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailNodeName(n.name)}>{t('nodes.actions.viewDetail')}</ActionMenuItem>
          {canReadWorkloads && (
            <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => navigate(`${ROUTE_PATHS.PODS}?cluster=${cluster.id}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(n.name)}`)}>
              {t('nodes.actions.viewPods')}
            </ActionMenuItem>
          )}
          {canUseAI && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => launchAiPrompt(buildNodeDiagnoseLaunch({ clusterId: cluster.id, nodeName: n.name, lang: i18n.language }))}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canSSH && <ActionMenuItem icon={<SquareTerminal className="h-4 w-4" />} onClick={() => setSshTarget(n)}>{t('nodes.actions.ssh')}</ActionMenuItem>}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={n.unschedulable ? <CheckCircle2 className="h-4 w-4" /> : <Ban className="h-4 w-4" />} onClick={() => void handleToggleCordon(n)}>
                {n.unschedulable ? t('nodes.actions.uncordon') : t('nodes.actions.cordon')}
              </ActionMenuItem>
              <ActionMenuItem icon={<Tags className="h-4 w-4" />} onClick={() => setMetaTarget(n)}>{t('nodes.actions.editMeta')}</ActionMenuItem>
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
    <div className="space-y-5">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Link to={ROUTE_PATHS.CLUSTERS} className="hover:text-foreground hover:underline">{t('clusters.detail.backToList')}</Link>
            <span>/</span><span className="font-mono">{cluster.code}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-2xl font-semibold tracking-tight">{cluster.name}</h1>
            <StatusBadge status={effectiveStatus} dot label={t(`clusters.status.${effectiveStatus}`)} />
            <ClusterEnvBadge environment={cluster.environment} />
            {allClusters.length > 1 && (
              <div className="w-48">
                <Select value={cluster.id} onValueChange={(nextId) => navigate(`${ROUTE_PATHS.CLUSTERS}/${nextId}`)}>
                  <SelectTrigger className="h-8 text-xs"><SelectValue placeholder={t('clusters.detail.switchCluster')} /></SelectTrigger>
                  <SelectContent>{allClusters.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} ({c.code})</SelectItem>)}</SelectContent>
                </Select>
              </div>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {canUseAI && cluster.enabled && (
            <Button
              variant="outline"
              size="sm"
              title={t('ai.oneClickDiagnoseTooltip')}
              className="border-indigo-500/40 bg-indigo-500/8 text-indigo-700 hover:bg-indigo-500/15 hover:text-indigo-800 dark:border-indigo-400/40 dark:bg-indigo-500/12 dark:text-indigo-300 dark:hover:bg-indigo-500/22"
              onClick={() => launchAiPrompt(buildClusterDiagnoseLaunch({ clusterId: cluster.id, clusterName: cluster.name, lang: i18n.language }))}
            >
              <Sparkles className="mr-1.5 h-4 w-4" />{t('ai.oneClickDiagnose')}
            </Button>
          )}
          {canReadNamespaces && cluster.enabled && (
            <Button variant="outline" size="sm" onClick={() => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`)}>
              <FolderGit2 className="mr-1.5 h-4 w-4" />{t('clusters.manageNamespaces')}
            </Button>
          )}
          {canApplyYaml && cluster.enabled && (
            <Button variant="outline" size="sm" onClick={() => setApplyYamlOpen(true)}>
              <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
            </Button>
          )}
          {cluster.enabled && (
            <>
              <Button variant="outline" size="sm" onClick={() => void handleSync()} disabled={syncing}>
                <RefreshCw className={`mr-1.5 h-4 w-4 ${syncing ? 'animate-spin' : ''}`} />{t('clusters.syncBtn')}
              </Button>
              <Button variant="outline" size="sm" onClick={() => void handleAsyncSync()} disabled={asyncSyncing}>
                <ListChecks className="mr-1.5 h-4 w-4" />{t('clusters.actions.asyncSync', { defaultValue: 'Async Sync' })}
              </Button>
            </>
          )}
          <ClusterActionMenu
            cluster={cluster} canWrite={canWrite} canReadNamespaces={canReadNamespaces} triggerVariant="button"
            onEdit={() => setEditOpen(true)} onRotateCredential={() => setCredOpen(true)}
            onToggleEnabled={async (c: Cluster) => {
              try {
                await clustersApi.patch(c.id, { enabled: !c.enabled, version: c.version });
                invalidateClusterContextCache();
                toast.success(t('clusters.toast.updated'));
                await refetch();
              } catch (err) {
                toast.error(err instanceof Error ? err.message : t('common.error'));
              }
            }}
            onRemove={() => setDeleteOpen(true)}
          />
        </div>
      </div>

      {cluster.enabled && (cluster.status === 'unreachable' || cluster.status === 'degraded') && cluster.status_message && (
        <Alert variant={cluster.status === 'unreachable' ? 'destructive' : 'default'}>
          <AlertDescription className="flex items-start gap-2 text-xs">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" /><span className="break-all">{cluster.status_message}</span>
          </AlertDescription>
        </Alert>
      )}

      {diagnostics?.cert_expiry?.cert_expiry_warning && (
        <Alert variant={diagnostics.cert_expiry.expired ? 'destructive' : 'default'} className={!diagnostics.cert_expiry.expired ? 'border-amber-500/50 bg-amber-500/10 text-amber-900 dark:text-amber-200' : undefined}>
          <AlertDescription className="flex items-start gap-2 text-xs">
            <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
            <span>
              {diagnostics.cert_expiry.message || t('clusters.detail.certExpiryWarning', {
                defaultValue: 'KubeConfig client certificate expires in {{days}} day(s) ({{date}}).',
                days: diagnostics.cert_expiry.days_until_expiry,
                date: formatDateTime(diagnostics.cert_expiry.client_cert_not_after),
              })}
            </span>
          </AlertDescription>
        </Alert>
      )}

      {diagnostics?.kubelet_skew?.has_skew && (
        <Alert className="border-amber-500/50 bg-amber-500/10 text-amber-900 dark:text-amber-200">
          <AlertDescription className="flex items-start gap-2 text-xs">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>
              {diagnostics.kubelet_skew.message || t('clusters.detail.kubeletSkewWarning', {
                defaultValue: 'Kubelet version skew detected across nodes ({{min}} .. {{max}}, minor skew {{skew}}).',
                min: diagnostics.kubelet_skew.min_version,
                max: diagnostics.kubelet_skew.max_version,
                skew: diagnostics.kubelet_skew.minor_skew,
              })}
            </span>
          </AlertDescription>
        </Alert>
      )}

      <Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-4">
        <TabsList>
          <TabsTrigger value="overview">{t('clusters.detail.tabOverview')}</TabsTrigger>
          <TabsTrigger value="nodes">{t('clusters.detail.tabNodes', { count: nodes.length || cluster.node_count })}</TabsTrigger>
          {cluster.enabled && <TabsTrigger value="events">{t('nodes.detail.tabEvents')}</TabsTrigger>}
        </TabsList>

        <TabsContent value="overview" className="space-y-4">
          <div className="grid gap-4 md:grid-cols-4">
            {kpis.map((k) => (
              <Card key={k.label}>
                <CardContent className="p-4">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0"><p className="text-xs font-medium text-muted-foreground">{k.label}</p>{k.value}</div>
                    <div className={`flex size-9 shrink-0 items-center justify-center rounded-lg ${k.iconBg}`}>{k.icon}</div>
                  </div>
                  {k.footer}
                </CardContent>
              </Card>
            ))}
          </div>

          <ExtendedResourceSummaryStrip items={extendedResources} />

          {diagnostics && (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card>
                <CardHeader className="pb-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <CardTitle className="text-base">{t('clusters.detail.connectivityChecks', { defaultValue: 'Connectivity & Control Plane (/readyz)' })}</CardTitle>
                    <StatusBadge status={diagStatusVariant(diagnostics.readyz_status)} dot label={`readyz: ${diagnostics.readyz_status}`} />
                  </div>
                </CardHeader>
                <CardContent className="space-y-3">
                  {diagnostics.readyz_message && (
                    <p className="rounded bg-muted/40 px-2.5 py-1.5 font-mono text-[11px] text-muted-foreground">{diagnostics.readyz_message}</p>
                  )}
                  <div className="grid gap-2 sm:grid-cols-2">
                    {diagnostics.checks.map((chk) => (
                      <div key={chk.key} className="flex items-start justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex items-center gap-1.5 font-medium">
                            {diagStatusVariant(chk.status) === 'ready'
                              ? <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500" />
                              : diagStatusVariant(chk.status) === 'warning'
                                ? <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-500" />
                                : <XCircle className="h-3.5 w-3.5 shrink-0 text-destructive" />}
                            <span className="truncate">{chk.name}</span>
                          </div>
                          {chk.message && <p className="truncate text-[11px] text-muted-foreground" title={chk.message}>{chk.message}</p>}
                        </div>
                        <span className="shrink-0 font-mono text-[11px] text-muted-foreground">{chk.latency_ms} ms</span>
                      </div>
                    ))}
                  </div>
                  {diagnostics.control_plane.length > 0 && (
                    <div className="space-y-1.5 pt-1">
                      <div className="text-xs font-medium text-muted-foreground">/readyz?verbose</div>
                      <div className="flex flex-wrap gap-1.5">
                        {diagnostics.control_plane.map((cp) => (
                          <Badge key={cp.name} variant={diagStatusVariant(cp.status) === 'ready' ? 'secondary' : 'destructive'} className="font-mono text-[10px]">
                            {cp.name}: {cp.status}
                          </Badge>
                        ))}
                      </div>
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-3">
                  <CardTitle className="text-base">{t('clusters.detail.coreComponents', { defaultValue: 'Core Components & Extended Resources' })}</CardTitle>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="grid gap-2 sm:grid-cols-2">
                    {diagnostics.core_components.map((comp) => (
                      <div key={comp.key} className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
                        <div className="min-w-0">
                          <div className="font-medium">{comp.name}</div>
                          {comp.version && <div className="font-mono text-[10px] text-muted-foreground">{comp.version}</div>}
                          {comp.message && <div className="truncate text-[10px] text-muted-foreground" title={comp.message}>{comp.message}</div>}
                        </div>
                        <StatusBadge status={diagStatusVariant(comp.status)} dot label={comp.status} />
                      </div>
                    ))}
                  </div>
                  {extendedResources.length > 0 && (
                    <div className="border-t pt-3">
                      <ExtendedResourceMatrix
                        capacity={diagnostics.extended_capacity}
                        allocatable={diagnostics.extended_allocatable}
                        requested={diagnostics.extended_requested}
                        title={t('nodes.detail.extendedResources', { defaultValue: 'Extended & Accelerator Resources' })}
                        compact
                      />
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          )}

          <Card>
            <CardHeader className="pb-3"><CardTitle className="text-base">{t('clusters.detail.metaTitle')}</CardTitle></CardHeader>
            <CardContent>
              <dl className="grid gap-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
                {metaItems.map((m, i) => (
                  <div key={i}><dt className="text-xs text-muted-foreground">{m.label}</dt><dd className={`mt-1 ${m.cls ?? ''}`}>{m.value}</dd></div>
                ))}
                {Object.keys(cluster.labels || {}).length > 0 && (
                  <div className="sm:col-span-2">
                    <dt className="text-xs text-muted-foreground">{t('clusters.detail.labels')}</dt>
                    <dd className="mt-1.5 flex flex-wrap gap-1.5">
                      {Object.entries(cluster.labels).map(([k, v]) => <Badge key={k} variant="secondary" className="font-mono text-[11px]">{k}={v}</Badge>)}
                    </dd>
                  </div>
                )}
                {cluster.description && (
                  <div className="sm:col-span-2 lg:col-span-3">
                    <dt className="text-xs text-muted-foreground">{t('clusters.form.description')}</dt>
                    <dd className="mt-1">{cluster.description}</dd>
                  </div>
                )}
              </dl>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="nodes" className="space-y-3">
          <ErrorNotice error={nodesError} retry={() => void refetch()} />
          <Card className="overflow-hidden">
            <CardContent className="p-0">
              <K8sDataTable
                columns={nodeCols}
                items={nodes}
                rowKey={(n) => n.name}
                loading={loading}
                minWidth="min-w-[1460px]"
                emptyIcon={<Server className="h-6 w-6 text-muted-foreground" />}
                emptyTitle={t('clusters.detail.noNodes')}
                emptyDescription=""
              />
            </CardContent>
          </Card>
        </TabsContent>

        {cluster.enabled && (
          <TabsContent value="events" className="space-y-3">
            <ErrorNotice error={eventsError} retry={() => void loadClusterEvents()} />
            <Card className="overflow-hidden">
              <div className="flex flex-wrap items-center gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
                <SearchInput
                  value={eventsSearch}
                  onChange={(v) => { setEventsSearch(v); setEventsPage(1); }}
                  placeholder={t('pods.eventsSearchPlaceholder')}
                  className="min-w-[220px] flex-1"
                />
                <SelectFilter
                  value={eventsType}
                  onChange={(v) => { setEventsType(v); setEventsPage(1); }}
                  ariaLabel={t('pods.allEventTypes')}
                  width="w-36"
                  options={[
                    { value: 'all', label: t('pods.allEventTypes') },
                    { value: 'Normal', label: t('pods.eventTypes.normal') },
                    { value: 'Warning', label: t('pods.eventTypes.warning') },
                  ]}
                />
                <SelectFilter
                  value={eventsKind}
                  onChange={(v) => { setEventsKind(v); setEventsPage(1); }}
                  ariaLabel={t('pods.events.filterInvolvedKind', { defaultValue: 'Filter by resource kind' })}
                  width="w-40"
                  options={[
                    { value: 'all', label: t('pods.events.allInvolvedKinds', { defaultValue: 'All Kinds' }) },
                    { value: 'Node', label: 'Node' },
                    { value: 'Pod', label: 'Pod' },
                    { value: 'Deployment', label: 'Deployment' },
                    { value: 'ReplicaSet', label: 'ReplicaSet' },
                    { value: 'StatefulSet', label: 'StatefulSet' },
                    { value: 'DaemonSet', label: 'DaemonSet' },
                    { value: 'Job', label: 'Job' },
                    { value: 'PersistentVolumeClaim', label: 'PVC' },
                  ]}
                />
                <Button variant="outline" size="sm" onClick={() => void loadClusterEvents()} disabled={eventsLoading}>
                  <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${eventsLoading ? 'animate-spin' : ''}`} />
                  {t('common.refresh')}
                </Button>
              </div>
              <CardContent className="p-4">
                <EventsListPanel events={events} loading={eventsLoading} showInvolvedFilter={false} />
                {eventsTotal > 0 && (
                  <ServerPaginationBar
                    page={eventsPage}
                    pageSize={eventsPageSize}
                    total={eventsTotal}
                    onPageChange={setEventsPage}
                    onPageSizeChange={(n) => { setEventsPageSize(n); setEventsPage(1); }}
                    className="mt-4"
                  />
                )}
              </CardContent>
            </Card>
          </TabsContent>
        )}
      </Tabs>

      <ClusterEditDialog cluster={cluster} open={editOpen} onOpenChange={setEditOpen} onSave={async (id, patchData) => { await clustersApi.patch(id, patchData); invalidateClusterContextCache(); toast.success(t('clusters.toast.updated')); await refetch(); }} />
      <ClusterImportSheet open={credOpen} mode="credential" targetCluster={cluster} onOpenChange={setCredOpen} onTestConnection={(input) => clustersApi.testConnection(input)} onCreate={async () => {}} onRotateCredential={async (id, credData) => { await clustersApi.updateCredential(id, credData); invalidateClusterContextCache(); toast.success(t('clusters.toast.credentialUpdated')); await refetch(); }} />
      <ClusterDeleteDialog cluster={cluster} open={deleteOpen} onOpenChange={setDeleteOpen} onConfirm={async (c) => { await clustersApi.remove(c.id, c.version); invalidateClusterContextCache(); toast.success(t('clusters.toast.removed')); navigate(ROUTE_PATHS.CLUSTERS); }} />
      <ApplyYamlDialog open={applyYamlOpen} clusterId={cluster.id} onOpenChange={setApplyYamlOpen} onApplied={() => void refetch()} />

      <NodeDrainDialog
        open={Boolean(drainTarget)}
        clusterId={cluster.id}
        node={drainTarget}
        onOpenChange={(o) => { if (!o) setDrainTarget(null); }}
        onCompleted={() => void refetch()}
        onNavigateToTasks={() => navigate(ROUTE_PATHS.TASKS)}
      />
      <NodeMetaDialog
        open={Boolean(metaTarget)}
        clusterId={cluster.id}
        node={metaTarget}
        onOpenChange={(o) => { if (!o) setMetaTarget(null); }}
        onSaved={() => void refetch()}
      />
      <NodeWebSshSheet open={Boolean(sshTarget)} clusterId={cluster.id} node={sshTarget} onOpenChange={(o) => { if (!o) setSshTarget(null); }} />

      <NodeDetailSheet
        open={Boolean(detailNodeName)}
        clusterId={cluster.id}
        nodeName={detailNodeName}
        liveMetric={detailNodeName && nodeMetrics?.available ? nodeMetrics.items[detailNodeName] : undefined}
        onOpenChange={(o) => { if (!o) setDetailNodeName(null); }}
        onOpenPodsPage={canReadWorkloads ? (nodeName) => navigate(`${ROUTE_PATHS.PODS}?cluster=${cluster.id}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(nodeName)}`) : undefined}
        onToggleCordon={canWrite ? handleToggleCordon : undefined}
        onEditMeta={canWrite ? setMetaTarget : undefined}
        onOpenSsh={canSSH ? setSshTarget : undefined}
        onDrain={canWrite ? setDrainTarget : undefined}
        onUpdated={() => void refetch()}
      />
    </div>
  );
}
