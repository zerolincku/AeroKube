import { useCallback, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Activity, AlertTriangle, ArrowLeft, Boxes, Cpu, FolderGit2, HardDrive, RefreshCw } from 'lucide-react';
import { toast } from 'sonner';
import {
  clustersApi,
  type Cluster,
  type ClusterNode,
} from '@/api/modules/clusters';
import {
  k8sResourcesApi,
  type NodeMetricsSnapshot,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { ClusterEnvBadge, NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  ClusterActionMenu,
  ClusterDeleteDialog,
  ClusterEditDialog,
  ClusterImportSheet,
} from '@/components/resource-actions';

interface ClusterDetailBundle {
  cluster: Cluster;
  allClusters: Cluster[];
  nodes: ClusterNode[];
  nodeMetrics: NodeMetricsSnapshot;
}

export default function ClusterDetailPage() {
  const { clusterId = '' } = useParams<{ clusterId: string }>();
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((state) => state.identity);
  const canWrite = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');

  const [syncing, setSyncing] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [credOpen, setCredOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  const fetcher = useCallback(async (): Promise<ClusterDetailBundle> => {
    const [detail, listRes] = await Promise.all([
      clustersApi.get(clusterId),
      clustersApi.list({ page: 1, page_size: 100 }),
    ]);
    let nodeItems: ClusterNode[] = [];
    let nodeMetrics: NodeMetricsSnapshot = { available: false, items: {} };
    if (detail.enabled) {
      const [nodesRes, metricsRes] = await Promise.all([
        clustersApi.listNodes(clusterId).catch(() => [] as ClusterNode[]),
        k8sResourcesApi
          .getNodeMetrics(clusterId)
          .catch(() => ({ available: false, items: {} }) as NodeMetricsSnapshot),
      ]);
      nodeItems = nodesRes;
      nodeMetrics = metricsRes;
    }
    return {
      cluster: detail,
      allClusters: listRes.items,
      nodes: nodeItems,
      nodeMetrics,
    };
  }, [clusterId]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: clusterId,
  });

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
    } finally {
      setSyncing(false);
    }
  };

  if (loading && !cluster) {
    return <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  }

  if (error || !cluster) {
    return (
      <div className="space-y-4">
        <Button variant="ghost" size="sm" asChild>
          <Link to={ROUTE_PATHS.CLUSTERS}>
            <ArrowLeft className="mr-1.5 h-4 w-4" />
            {t('clusters.detail.backToList')}
          </Link>
        </Button>
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          {error?.message || t('notFound.description')}
        </div>
      </div>
    );
  }

  const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
  const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
  const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);

  return (
    <div className="space-y-5">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Link to={ROUTE_PATHS.CLUSTERS} className="hover:text-foreground hover:underline">
              {t('clusters.detail.backToList')}
            </Link>
            <span>/</span>
            <span className="font-mono">{cluster.code}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-2xl font-semibold tracking-tight">{cluster.name}</h1>
            <StatusBadge
              status={effectiveStatus}
              dot
              label={t(`clusters.status.${effectiveStatus}`)}
            />
            <ClusterEnvBadge environment={cluster.environment} />
            {allClusters.length > 1 && (
              <div className="w-48">
                <Select
                  value={cluster.id}
                  onValueChange={(nextId) => navigate(`${ROUTE_PATHS.CLUSTERS}/${nextId}`)}
                >
                  <SelectTrigger className="h-8 text-xs">
                    <SelectValue placeholder={t('clusters.detail.switchCluster')} />
                  </SelectTrigger>
                  <SelectContent>
                    {allClusters.map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.name} ({c.code})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {canReadNamespaces && cluster.enabled && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`)}
            >
              <FolderGit2 className="mr-1.5 h-4 w-4" />
              {t('clusters.manageNamespaces')}
            </Button>
          )}
          {cluster.enabled && (
            <Button variant="outline" size="sm" onClick={() => void handleSync()} disabled={syncing}>
              <RefreshCw className={`mr-1.5 h-4 w-4 ${syncing ? 'animate-spin' : ''}`} />
              {t('clusters.syncBtn')}
            </Button>
          )}
          <ClusterActionMenu
            cluster={cluster}
            canWrite={canWrite}
            canReadNamespaces={canReadNamespaces}
            triggerVariant="button"
            onOpenNamespaces={(c) => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${c.id}`)}
            onSync={() => void handleSync()}
            onEdit={() => setEditOpen(true)}
            onRotateCredential={() => setCredOpen(true)}
            onToggleEnabled={async (c) => {
              await clustersApi.patch(c.id, { enabled: !c.enabled, version: c.version });
              toast.success(t('clusters.toast.updated'));
              await refetch();
            }}
            onRemove={() => setDeleteOpen(true)}
          />
        </div>
      </div>

      {cluster.enabled &&
        (cluster.status === 'unreachable' || cluster.status === 'degraded') &&
        cluster.status_message && (
          <Alert variant={cluster.status === 'unreachable' ? 'destructive' : 'default'}>
            <AlertDescription className="flex items-start gap-2 text-xs">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span className="break-all">{cluster.status_message}</span>
            </AlertDescription>
          </Alert>
        )}

      <Tabs defaultValue="overview" className="space-y-4">
        <TabsList>
          <TabsTrigger value="overview">{t('clusters.detail.tabOverview')}</TabsTrigger>
          <TabsTrigger value="nodes">
            {t('clusters.detail.tabNodes', { count: nodes.length || cluster.node_count })}
          </TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="space-y-4">
          <div className="grid gap-4 md:grid-cols-4">
            <Card>
              <CardContent className="p-4">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <p className="text-xs font-medium text-muted-foreground">{t('clusters.columns.nodes')}</p>
                    <p className="mt-2 text-2xl font-bold tabular-nums">
                      {cluster.node_ready_count} <span className="text-base font-medium text-muted-foreground">/ {cluster.node_count}</span>
                    </p>
                  </div>
                  <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
                    <Activity className="size-4" />
                  </div>
                </div>
                <p className="mt-3 text-xs text-muted-foreground font-mono">
                  {t('clusters.columns.version')}: {cluster.kubernetes_version || '—'}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="p-4">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <p className="text-xs font-medium text-muted-foreground">{t('clusters.detail.podsCount')}</p>
                    <p className="mt-2 text-2xl font-bold tabular-nums">{cluster.pod_count}</p>
                  </div>
                  <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400">
                    <Boxes className="size-4" />
                  </div>
                </div>
                <p className="mt-3 text-xs text-muted-foreground tabular-nums">
                  {t('clusters.detail.namespacesCount')}:{' '}
                  {canReadNamespaces && cluster.enabled ? (
                    <Link
                      to={`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`}
                      className="font-medium text-primary hover:underline"
                    >
                      {cluster.namespace_count}
                    </Link>
                  ) : (
                    cluster.namespace_count
                  )}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="p-4">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="text-xs font-medium text-muted-foreground">{t('clusters.columns.cpu')}</p>
                    <p className="mt-2 truncate text-lg font-semibold tabular-nums">
                      {formatCPUMilli(cluster.cpu_requested_milli)} / {formatCPUMilli(cluster.cpu_allocatable_milli)}
                    </p>
                  </div>
                  <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-indigo-500/10 text-indigo-600 dark:text-indigo-400">
                    <Cpu className="size-4" />
                  </div>
                </div>
                <Progress value={cpuPct} variant={progressVariantForPercent(cpuPct)} className="mt-3 h-1.5" />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="p-4">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="text-xs font-medium text-muted-foreground">{t('clusters.columns.memory')}</p>
                    <p className="mt-2 truncate text-lg font-semibold tabular-nums">
                      {formatBytes(cluster.memory_requested_bytes)} / {formatBytes(cluster.memory_allocatable_bytes)}
                    </p>
                  </div>
                  <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-amber-500/10 text-amber-600 dark:text-amber-400">
                    <HardDrive className="size-4" />
                  </div>
                </div>
                <Progress value={memPct} variant={progressVariantForPercent(memPct)} className="mt-3 h-1.5" />
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader className="pb-3">
              <CardTitle className="text-base">{t('clusters.detail.metaTitle')}</CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="grid gap-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.detail.apiServer')}</dt>
                  <dd className="mt-1 font-mono text-xs break-all">{cluster.api_server_url}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">
                    <LabelWithTooltip
                      label={t('clusters.detail.clusterUid')}
                      tooltip={t('clusters.detail.clusterUidHelp')}
                    />
                  </dt>
                  <dd className="mt-1 font-mono text-xs">{cluster.cluster_uid || '—'}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.detail.connectionMode')}</dt>
                  <dd className="mt-1">{t('clusters.detail.modeDirect')}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.detail.tlsMode')}</dt>
                  <dd className="mt-1">
                    {cluster.insecure_skip_tls_verify
                      ? t('clusters.detail.tlsInsecure')
                      : t('clusters.detail.tlsStandard')}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.detail.latency')}</dt>
                  <dd className="mt-1">{cluster.api_latency_ms > 0 ? `${cluster.api_latency_ms} ms` : '—'}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.columns.lastSynced')}</dt>
                  <dd className="mt-1">{formatDateTime(cluster.last_synced_at)}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">{t('clusters.detail.createdAt')}</dt>
                  <dd className="mt-1">{formatDateTime(cluster.created_at)}</dd>
                </div>
                {Object.keys(cluster.labels || {}).length > 0 && (
                  <div className="sm:col-span-2">
                    <dt className="text-xs text-muted-foreground">{t('clusters.detail.labels')}</dt>
                    <dd className="mt-1.5 flex flex-wrap gap-1.5">
                      {Object.entries(cluster.labels).map(([k, v]) => (
                        <Badge key={k} variant="secondary" className="font-mono text-[11px]">
                          {k}={v}
                        </Badge>
                      ))}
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
              <div className="overflow-x-auto">
                <Table className="min-w-[920px]">
                  <TableHeader>
                    <TableRow className="bg-muted/30">
                      <TableHead>
                        <LabelWithTooltip
                          label={t('clusters.detail.nodeColumns.name')}
                          tooltip={t('clusters.detail.nodeColumns.nameHelp')}
                        />
                      </TableHead>
                      <TableHead>{t('clusters.detail.nodeColumns.roles')}</TableHead>
                      <TableHead>{t('clusters.detail.nodeColumns.status')}</TableHead>
                      <TableHead>{t('clusters.detail.nodeColumns.version')}</TableHead>
                      <TableHead>{t('clusters.detail.nodeColumns.os')}</TableHead>
                      <TableHead>{t('clusters.detail.nodeColumns.pods')}</TableHead>
                      <TableHead>
                        <LabelWithTooltip
                          label={t('clusters.detail.nodeColumns.cpu')}
                          tooltip={t('clusters.columns.cpuHelp')}
                        />
                      </TableHead>
                      <TableHead>
                        <LabelWithTooltip
                          label={t('clusters.detail.nodeColumns.memory')}
                          tooltip={t('clusters.columns.memoryHelp')}
                        />
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {nodes.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={8} className="h-24 text-center text-muted-foreground">
                          {t('clusters.detail.noNodes')}
                        </TableCell>
                      </TableRow>
                    ) : (
                      nodes.map((node) => {
                        const liveMetric = nodeMetrics?.available ? nodeMetrics.items[node.name] : undefined;
                        return (
                          <TableRow key={node.name}>
                            <TableCell>
                              <div className="font-medium">{node.name}</div>
                              <div className="font-mono text-xs text-muted-foreground">{node.internal_ip || '—'}</div>
                            </TableCell>
                            <TableCell>
                              <div className="flex flex-wrap gap-1">
                                {node.roles.map((r) => (
                                  <Badge key={r} variant="secondary" className="text-[11px]">
                                    {r}
                                  </Badge>
                                ))}
                              </div>
                            </TableCell>
                            <TableCell>
                              <div className="flex flex-col items-start gap-1">
                                <StatusBadge
                                  status={node.status === 'Ready' ? 'ready' : 'notready'}
                                  dot
                                  label={
                                    node.status === 'Ready'
                                      ? t('clusters.detail.nodeReady')
                                      : t('clusters.detail.nodeNotReady')
                                  }
                                />
                                {node.unschedulable && (
                                  <span className="text-[11px] text-amber-600">
                                    {t('clusters.detail.unschedulable')}
                                  </span>
                                )}
                              </div>
                            </TableCell>
                            <TableCell className="text-xs">
                              <div className="font-mono">{node.kubelet_version || '—'}</div>
                              <div className="text-muted-foreground">{node.container_runtime || '—'}</div>
                            </TableCell>
                            <TableCell className="text-xs">
                              <div>{node.os_image || '—'}</div>
                              <div className="text-muted-foreground">{node.architecture}</div>
                            </TableCell>
                            <TableCell className="text-xs">
                              {node.pod_count} / {node.pod_capacity}
                            </TableCell>
                            <TableCell className="w-48">
                              <NodeResourceUsageBar
                                kind="cpu"
                                liveValue={liveMetric?.cpu_milli}
                                requestedValue={node.cpu_requested_milli}
                                allocatableValue={node.cpu_allocatable_milli}
                                capacityValue={node.cpu_capacity_milli}
                              />
                            </TableCell>
                            <TableCell className="w-48">
                              <NodeResourceUsageBar
                                kind="memory"
                                liveValue={liveMetric?.memory_bytes}
                                requestedValue={node.memory_requested_bytes}
                                allocatableValue={node.memory_allocatable_bytes}
                                capacityValue={node.memory_capacity_bytes}
                              />
                            </TableCell>
                          </TableRow>
                        );
                      })
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <ClusterEditDialog
        cluster={cluster}
        open={editOpen}
        onOpenChange={setEditOpen}
        onSave={async (id, patchData) => {
          await clustersApi.patch(id, patchData);
          toast.success(t('clusters.toast.updated'));
          await refetch();
        }}
      />

      <ClusterImportSheet
        open={credOpen}
        mode="credential"
        targetCluster={cluster}
        onOpenChange={setCredOpen}
        onTestConnection={(input) => clustersApi.testConnection(input)}
        onCreate={async () => {}}
        onRotateCredential={async (id, credData) => {
          await clustersApi.updateCredential(id, credData);
          toast.success(t('clusters.toast.credentialUpdated'));
          await refetch();
        }}
      />

      <ClusterDeleteDialog
        cluster={cluster}
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        onConfirm={async (c) => {
          await clustersApi.remove(c.id, c.version);
          toast.success(t('clusters.toast.removed'));
          navigate(ROUTE_PATHS.CLUSTERS);
        }}
      />
    </div>
  );
}
