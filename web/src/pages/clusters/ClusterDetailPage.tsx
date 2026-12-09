import { useCallback, useState, type ReactNode } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Activity, AlertTriangle, ArrowLeft, Boxes, Cpu, FolderGit2, HardDrive, RefreshCw, Server } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type Cluster, type ClusterNode } from '@/api/modules/clusters';
import { k8sResourcesApi, type NodeMetricsSnapshot } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { ClusterEnvBadge, NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { K8sDataTable, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ClusterActionMenu, ClusterDeleteDialog, ClusterEditDialog, ClusterImportSheet, NodeDetailSheet } from '@/components/resource-actions';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';

export default function ClusterDetailPage() {
  const { clusterId = '' } = useParams<{ clusterId: string }>();
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canReadWorkloads = can(identity, 'workloads.read');

  const [syncing, setSyncing] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [credOpen, setCredOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [detailNodeName, setDetailNodeName] = useState<string | null>(null);

  const fetcher = useCallback(async () => {
    const [cluster, listRes] = await Promise.all([clustersApi.get(clusterId), clustersApi.list({ page: 1, page_size: 100 })]);
    const empty: NodeMetricsSnapshot = { available: false, items: {} };
    const [nodes, nodeMetrics] = cluster.enabled
      ? await Promise.all([clustersApi.listNodes(clusterId).catch(() => [] as ClusterNode[]), k8sResourcesApi.getNodeMetrics(clusterId).catch(() => empty)])
      : [[] as ClusterNode[], empty];
    return { cluster, allClusters: listRes.items, nodes, nodeMetrics };
  }, [clusterId]);

  const { data, loading, error, refetch } = useFetchData(fetcher, { requestKey: clusterId });
  const cluster = data?.cluster ?? null;
  const allClusters = data?.allClusters ?? [];
  const nodes = data?.nodes ?? [];
  const nodeMetrics = data?.nodeMetrics;

  const handleSync = async () => {
    if (!cluster) return;
    setSyncing(true);
    try {
      await clustersApi.sync(cluster.id);
      toast.success(t('clusters.toast.synced'));
      await refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally { setSyncing(false); }
  };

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

  const kpis: { label: string; value: ReactNode; footer: ReactNode; icon: ReactNode; iconBg: string }[] = [
    {
      label: t('clusters.columns.nodes'),
      value: <p className="mt-2 text-2xl font-bold tabular-nums">{cluster.node_ready_count} <span className="text-base font-medium text-muted-foreground">/ {cluster.node_count}</span></p>,
      footer: <p className="mt-3 font-mono text-xs text-muted-foreground">{t('clusters.columns.version')}: {cluster.kubernetes_version || '—'}</p>,
      icon: <Activity className="size-4" />, iconBg: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
    },
    {
      label: t('clusters.detail.podsCount'),
      value: <p className="mt-2 text-2xl font-bold tabular-nums">{cluster.pod_count}</p>,
      footer: (
        <p className="mt-3 text-xs text-muted-foreground tabular-nums">
          {t('clusters.detail.namespacesCount')}:{' '}
          {canReadNamespaces && cluster.enabled
            ? <Link to={`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`} className="font-medium text-primary hover:underline">{cluster.namespace_count}</Link>
            : cluster.namespace_count}
        </p>
      ),
      icon: <Boxes className="size-4" />, iconBg: 'bg-blue-500/10 text-blue-600 dark:text-blue-400',
    },
    {
      label: t('clusters.columns.cpu'),
      value: <p className="mt-2 truncate text-lg font-semibold tabular-nums">{formatCPUMilli(cluster.cpu_requested_milli)} / {formatCPUMilli(cluster.cpu_allocatable_milli)}</p>,
      footer: <Progress value={cpuPct} variant={progressVariantForPercent(cpuPct)} className="mt-3 h-1.5" />,
      icon: <Cpu className="size-4" />, iconBg: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400',
    },
    {
      label: t('clusters.columns.memory'),
      value: <p className="mt-2 truncate text-lg font-semibold tabular-nums">{formatBytes(cluster.memory_requested_bytes)} / {formatBytes(cluster.memory_allocatable_bytes)}</p>,
      footer: <Progress value={memPct} variant={progressVariantForPercent(memPct)} className="mt-3 h-1.5" />,
      icon: <HardDrive className="size-4" />, iconBg: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    },
  ];

  const metaItems: { label: ReactNode; value: ReactNode; cls?: string }[] = [
    { label: t('clusters.detail.apiServer'), value: cluster.api_server_url, cls: 'font-mono text-xs break-all' },
    { label: <LabelWithTooltip label={t('clusters.detail.clusterUid')} tooltip={t('clusters.detail.clusterUidHelp')} />, value: cluster.cluster_uid || '—', cls: 'font-mono text-xs' },
    { label: t('clusters.detail.connectionMode'), value: t('clusters.detail.modeDirect') },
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
            className="text-left font-mono font-medium hover:text-primary hover:underline"
            onClick={() => setDetailNodeName(n.name)}
          >
            {n.name}
          </button>
          <div className="font-mono text-xs text-muted-foreground">{n.internal_ip || '—'}</div>
        </>
      ),
    },
    { header: t('clusters.detail.nodeColumns.roles'), render: (n) => <div className="flex flex-wrap gap-1">{n.roles.map((r) => <Badge key={r} variant="secondary" className="text-[11px]">{r}</Badge>)}</div> },
    {
      header: t('clusters.detail.nodeColumns.status'),
      render: (n) => (
        <div className="flex flex-col items-start gap-1">
          <StatusBadge status={n.status === 'Ready' ? 'ready' : 'notready'} dot label={n.status === 'Ready' ? t('clusters.detail.nodeReady') : t('clusters.detail.nodeNotReady')} />
          {n.unschedulable && <span className="text-[11px] text-amber-600">{t('clusters.detail.unschedulable')}</span>}
        </div>
      ),
    },
    { header: t('clusters.detail.nodeColumns.version'), cellClassName: 'text-xs', render: (n) => (<><div className="font-mono">{n.kubelet_version || '—'}</div><div className="text-muted-foreground">{n.container_runtime || '—'}</div></>) },
    { header: t('clusters.detail.nodeColumns.os'), cellClassName: 'text-xs', render: (n) => (<><div>{n.os_image || '—'}</div><div className="text-muted-foreground">{n.architecture}</div></>) },
    { header: t('clusters.detail.nodeColumns.pods'), cellClassName: 'text-xs', render: (n) => `${n.pod_count} / ${n.pod_capacity}` },
    {
      header: <LabelWithTooltip label={t('clusters.detail.nodeColumns.cpu')} tooltip={t('clusters.columns.cpuHelp')} />, cellClassName: 'w-48',
      render: (n) => <NodeResourceUsageBar kind="cpu" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.cpu_milli : undefined} requestedValue={n.cpu_requested_milli} allocatableValue={n.cpu_allocatable_milli} capacityValue={n.cpu_capacity_milli} />,
    },
    {
      header: <LabelWithTooltip label={t('clusters.detail.nodeColumns.memory')} tooltip={t('clusters.columns.memoryHelp')} />, cellClassName: 'w-48',
      render: (n) => <NodeResourceUsageBar kind="memory" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.memory_bytes : undefined} requestedValue={n.memory_requested_bytes} allocatableValue={n.memory_allocatable_bytes} capacityValue={n.memory_capacity_bytes} />,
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
          {canReadNamespaces && cluster.enabled && (
            <Button variant="outline" size="sm" onClick={() => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`)}>
              <FolderGit2 className="mr-1.5 h-4 w-4" />{t('clusters.manageNamespaces')}
            </Button>
          )}
          {cluster.enabled && (
            <Button variant="outline" size="sm" onClick={() => void handleSync()} disabled={syncing}>
              <RefreshCw className={`mr-1.5 h-4 w-4 ${syncing ? 'animate-spin' : ''}`} />{t('clusters.syncBtn')}
            </Button>
          )}
          <ClusterActionMenu
            cluster={cluster} canWrite={canWrite} canReadNamespaces={canReadNamespaces} triggerVariant="button"
            onEdit={() => setEditOpen(true)} onRotateCredential={() => setCredOpen(true)}
            onToggleEnabled={async (c: Cluster) => { await clustersApi.patch(c.id, { enabled: !c.enabled, version: c.version }); toast.success(t('clusters.toast.updated')); await refetch(); }}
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

      <Tabs defaultValue="overview" className="space-y-4">
        <TabsList>
          <TabsTrigger value="overview">{t('clusters.detail.tabOverview')}</TabsTrigger>
          <TabsTrigger value="nodes">{t('clusters.detail.tabNodes', { count: nodes.length || cluster.node_count })}</TabsTrigger>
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

        <TabsContent value="nodes">
          <Card className="overflow-hidden">
            <CardContent className="p-0">
              <K8sDataTable columns={nodeCols} items={nodes} rowKey={(n) => n.name} loading={false} minWidth="min-w-[920px]" emptyIcon={<Server className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('clusters.detail.noNodes')} emptyDescription="" />
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <ClusterEditDialog cluster={cluster} open={editOpen} onOpenChange={setEditOpen} onSave={async (id, patchData) => { await clustersApi.patch(id, patchData); toast.success(t('clusters.toast.updated')); await refetch(); }} />
      <ClusterImportSheet open={credOpen} mode="credential" targetCluster={cluster} onOpenChange={setCredOpen} onTestConnection={(input) => clustersApi.testConnection(input)} onCreate={async () => {}} onRotateCredential={async (id, credData) => { await clustersApi.updateCredential(id, credData); toast.success(t('clusters.toast.credentialUpdated')); await refetch(); }} />
      <ClusterDeleteDialog cluster={cluster} open={deleteOpen} onOpenChange={setDeleteOpen} onConfirm={async (c) => { await clustersApi.remove(c.id, c.version); toast.success(t('clusters.toast.removed')); navigate(ROUTE_PATHS.CLUSTERS); }} />
      <NodeDetailSheet
        open={Boolean(detailNodeName)}
        clusterId={cluster.id}
        nodeName={detailNodeName}
        liveMetric={detailNodeName && nodeMetrics?.available ? nodeMetrics.items[detailNodeName] : undefined}
        onOpenChange={(o) => { if (!o) setDetailNodeName(null); }}
        onOpenPodsPage={canReadWorkloads ? (nodeName) => navigate(`${ROUTE_PATHS.PODS}?cluster=${cluster.id}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(nodeName)}`) : undefined}
      />
    </div>
  );
}
