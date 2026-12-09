import { useCallback, useEffect, useMemo, useState, type ComponentType } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Activity, AlertTriangle, ArrowRight, Box, CheckCircle2, Cpu, Database, Eye,
  FileCode2, FolderGit2, HardDrive, Layers, Network, Package,
  Puzzle, RefreshCw, ScrollText, Server, ShieldCheck, Terminal, Users, KeyRound,
  ChevronDown, ChevronUp,
} from 'lucide-react';
import { can, type Page, type Resource } from '@/api/modules/rbac';
import { clustersApi, type Cluster, type ClusterListResult, type ClusterOverviewSummary } from '@/api/modules/clusters';
import { k8sResourcesApi, type K8sEventItem, type PodItem } from '@/api/modules/k8sResources';
import { tasksApi, type AsyncTask } from '@/api/modules/tasks';
import { useStore } from '@/store/useStore';
import { useRemote } from '@/hooks/use-remote';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { ErrorNotice, PageHeader } from '@/components/rbac/shared';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { AutoRefreshControl, type AutoRefreshInterval } from '@/components/k8s/K8sPrimitives';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { PodDetailSheet, type PodDetailTab } from '@/components/resource-actions/PodDetailSheet';
import { ClusterEnvBadge, ClusterKpiGrid, ClusterOnboardingCard } from '@/components/clusters/cluster-ui';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { StatusBadge } from '@/components/ui/status-badge';

const EMPTY_SUMMARY: ClusterOverviewSummary = {
  total_clusters: 0, ready_clusters: 0, abnormal_clusters: 0, disabled_clusters: 0,
  total_nodes: 0, ready_nodes: 0, total_pods: 0,
  cpu_capacity_milli: 0, cpu_allocatable_milli: 0, cpu_requested_milli: 0,
  memory_capacity_bytes: 0, memory_allocatable_bytes: 0, memory_requested_bytes: 0,
};

interface ResourceCountStat {
  total: number;
  healthy: number;
  abnormal: number;
}

interface FocusedClusterTelemetry {
  deployments?: ResourceCountStat;
  statefulsets?: ResourceCountStat;
  daemonsets?: ResourceCountStat;
  pods?: ResourceCountStat;
  services?: { total: number };
  pvcs?: ResourceCountStat;
  attentionPods: PodItem[];
  warningEvents: K8sEventItem[];
}

const HEALTHY_POD_STATUSES = new Set(['running', 'succeeded', 'completed']);
const HEALTHY_WORKLOAD_STATUSES = new Set(['running', 'completed', 'active']);

function isAbnormalPod(pod: PodItem): boolean {
  return !HEALTHY_POD_STATUSES.has((pod.status || '').toLowerCase());
}

function summarizeWorkloads(items: Array<{ status: string }>, total: number): ResourceCountStat {
  let healthy = 0;
  let abnormal = 0;
  for (const w of items) {
    const s = (w.status || '').toLowerCase();
    if (HEALTHY_WORKLOAD_STATUSES.has(s)) healthy++;
    else if (s !== 'paused' && s !== 'stopped') abnormal++;
  }
  return { total, healthy, abnormal };
}

function summarizePods(items: PodItem[], total: number): ResourceCountStat {
  let healthy = 0;
  let abnormal = 0;
  for (const p of items) {
    if (isAbnormalPod(p)) abnormal++;
    else healthy++;
  }
  return { total, healthy, abnormal };
}

function pickAttentionPods(items: PodItem[]): PodItem[] {
  const abnormal = items
    .filter(isAbnormalPod)
    .sort((a, b) => b.restarts - a.restarts || a.name.localeCompare(b.name));
  if (abnormal.length > 0) return abnormal.slice(0, 6);
  return items
    .filter((p) => p.restarts > 0)
    .sort((a, b) => b.restarts - a.restarts || a.name.localeCompare(b.name))
    .slice(0, 6);
}

// ---- Fallback panel for non-cluster RBAC-only users ----

function GovernanceMetricRow({ kind }: { kind: 'users' | 'roles' | 'permissions' }) {
  const { t } = useTranslation();
  const result = useRemote<Page<Resource>>(`/rbac/${kind}`, { page_size: 1 });
  const Icon = kind === 'users' ? Users : kind === 'roles' ? ShieldCheck : KeyRound;
  return (
    <Link to={`/rbac/${kind}`} className="flex items-center justify-between rounded-lg border bg-muted/20 px-3.5 py-2.5 transition-colors hover:border-primary/40 hover:bg-accent/40">
      <div className="flex items-center gap-2.5">
        <span className="flex size-8 items-center justify-center rounded-md bg-primary/10 text-primary"><Icon className="size-4" /></span>
        <span className="text-sm font-medium">{t(`rbac.${kind}`)}</span>
      </div>
      <div className="flex items-center gap-2">
        <span className="text-lg font-semibold tabular-nums">{result.data?.total ?? '—'}</span>
        <ArrowRight className="size-3.5 text-muted-foreground" />
      </div>
    </Link>
  );
}

function RbacFallbackOverview() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const [showPermissions, setShowPermissions] = useState(false);
  if (!identity) return null;
  const readableKinds = (['users', 'roles', 'permissions'] as const).filter((k) => can(identity, `rbac.${k}.read`));

  return (
    <div className="grid gap-5 @4xl:grid-cols-2">
      {readableKinds.length > 0 && (
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-3">
            <CardTitle className="text-base">{t('overview.platformStats')}</CardTitle>
            {can(identity, 'rbac.audit.read') && (
              <Link to={ROUTE_PATHS.AUDITS} className="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
                <ScrollText className="size-3.5" />{t('overview.viewAudits')}
              </Link>
            )}
          </CardHeader>
          <CardContent className="space-y-2.5">
            {readableKinds.map((kind) => <GovernanceMetricRow key={kind} kind={kind} />)}
          </CardContent>
        </Card>
      )}
      <Card>
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between">
            <CardTitle className="text-base">{t('rbac.myAccess')}</CardTitle>
            <Link to={ROUTE_PATHS.ACCOUNT} className="text-xs font-medium text-primary hover:underline">{t('rbac.account')}</Link>
          </div>
          <p className="text-xs text-muted-foreground">{t('rbac.accessHint')}</p>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap gap-1.5">
            {identity.roles.map((role) => (
              <Badge key={role.id} variant="secondary" className="font-medium">
                {role.name}{!role.enabled && ` (${t('rbac.disabled')})`}
              </Badge>
            ))}
          </div>
          {identity.permissions.length > 0 ? (
            <div>
              <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground" onClick={() => setShowPermissions((p) => !p)}>
                {showPermissions ? <><ChevronUp className="mr-1 h-3.5 w-3.5" />{t('overview.hidePermissions')}</>
                  : <><ChevronDown className="mr-1 h-3.5 w-3.5" />{t('overview.showPermissions', { count: identity.permissions.length })}</>}
              </Button>
              {showPermissions && (
                <div className="mt-2.5 flex max-h-56 flex-wrap gap-1.5 overflow-auto rounded-lg border bg-muted/20 p-2.5">
                  {identity.permissions.map((p) => <code key={p} className="rounded border bg-background px-1.5 py-0.5 font-mono text-[11px]">{p}</code>)}
                </div>
              )}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">{t('rbac.noPermissions')}</p>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

// ---- Main Multi-Cluster Control Plane Overview ----

function ClusterInventoryCard({
  clusters,
  error,
  onRetry,
  canWrite,
  canReadWorkloads,
  canReadNamespaces,
  focusedClusterId,
  onSelectCluster,
}: {
  clusters: Cluster[];
  error?: Error;
  onRetry: () => void;
  canWrite: boolean;
  canReadWorkloads: boolean;
  canReadNamespaces: boolean;
  focusedClusterId: string;
  onSelectCluster: (id: string) => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3.5">
        <div>
          <CardTitle className="text-base">{t('overview.clusterInventory')}</CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">{t('overview.clusterInventoryHint')}</p>
        </div>
        <Button variant="ghost" size="sm" asChild className="h-8 text-xs">
          <Link to={ROUTE_PATHS.CLUSTERS}>{t('overview.viewAllClusters')}<ArrowRight className="ml-1 h-3.5 w-3.5" /></Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <ErrorNotice error={error} retry={onRetry} />
        {!error && clusters.length === 0 ? (
          <ClusterOnboardingCard
            title={t('overview.noClustersTitle')}
            description={t('overview.noClustersDesc')}
            actionLabel={canWrite ? t('overview.importCluster') : undefined}
            onAction={canWrite ? () => navigate(ROUTE_PATHS.CLUSTERS) : undefined}
          />
        ) : (
          <div className="divide-y">
            {clusters.map((cluster) => {
              const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
              const isFocused = cluster.id === focusedClusterId;
              const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
              const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);
              const showStatusNotice = cluster.enabled && (cluster.status === 'degraded' || cluster.status === 'unreachable') && cluster.status_message;

              return (
                <div
                  key={cluster.id}
                  onClick={() => { if (cluster.enabled) onSelectCluster(cluster.id); }}
                  className={`flex flex-col gap-3 px-5 py-3.5 transition-colors sm:flex-row sm:items-center sm:justify-between ${
                    cluster.enabled ? 'cursor-pointer' : 'opacity-75'
                  } ${isFocused ? 'bg-primary/[0.04] ring-1 ring-inset ring-primary/20' : 'hover:bg-muted/30'}`}
                >
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`}
                        onClick={(e) => e.stopPropagation()}
                        className="truncate text-sm font-semibold hover:text-primary hover:underline"
                      >
                        {cluster.name}
                      </Link>
                      <ClusterEnvBadge environment={cluster.environment} />
                      <StatusBadge status={effectiveStatus} dot label={t(`clusters.status.${effectiveStatus}`)} />
                      {isFocused && (
                        <Badge variant="outline" className="border-primary/40 bg-primary/10 px-1.5 py-0 text-[10px] text-primary">
                          {t('overview.focusedCluster')}
                        </Badge>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                      <span className="font-mono">{cluster.code}</span>
                      {cluster.kubernetes_version && <><span>·</span><span className="font-mono">{cluster.kubernetes_version}</span></>}
                      <span>·</span>
                      <span className="tabular-nums">{t('clusters.columns.nodes')}: {cluster.node_ready_count}/{cluster.node_count}</span>
                      <span>·</span>
                      <span className="tabular-nums">Pods: {cluster.pod_count}</span>
                      {cluster.namespace_count > 0 && (
                        <>
                          <span>·</span>
                          <span className="tabular-nums">NS: {cluster.namespace_count}</span>
                        </>
                      )}
                      {cluster.api_latency_ms > 0 && (
                        <>
                          <span>·</span>
                          <span className="font-mono tabular-nums">{cluster.api_latency_ms}ms</span>
                        </>
                      )}
                    </div>
                    {showStatusNotice && (
                      <p className="truncate text-[11px] text-amber-700 dark:text-amber-400" title={cluster.status_message}>
                        <AlertTriangle className="mr-1 inline h-3 w-3 align-text-bottom" />
                        {cluster.status_message}
                      </p>
                    )}
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-4" onClick={(e) => e.stopPropagation()}>
                    {[
                      { label: 'CPU', pct: cpuPct },
                      { label: 'MEM', pct: memPct },
                    ].map(({ label, pct }) => (
                      <div key={label} className="hidden w-24 space-y-1 md:block">
                        <div className="flex justify-between text-[11px] text-muted-foreground tabular-nums"><span>{label}</span><span>{pct}%</span></div>
                        <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5" />
                      </div>
                    ))}
                    <div className="flex items-center gap-1.5">
                      {canReadWorkloads && (
                        <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" asChild>
                          <Link to={`${ROUTE_PATHS.PODS}?cluster=${cluster.id}&namespace=${ALL_NAMESPACES}`}>
                            <Box className="mr-1 h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />Pod
                          </Link>
                        </Button>
                      )}
                      <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" asChild>
                        <Link to={`${ROUTE_PATHS.NODES}?cluster=${cluster.id}`}>
                          <Server className="mr-1 h-3.5 w-3.5 text-sky-600 dark:text-sky-400" />{t('clusters.columns.nodes')}
                        </Link>
                      </Button>
                      {canReadNamespaces && (
                        <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" asChild>
                          <Link to={`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`}>
                            <FolderGit2 className="mr-1 h-3.5 w-3.5 text-indigo-600 dark:text-indigo-400" />{t('namespaces.nav')}
                          </Link>
                        </Button>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function FocusedClusterWorkloadCard({
  enabledClusters,
  activeCluster,
  onSelectCluster,
  telemetry,
  loading,
  canReadWorkloads,
  canReadResources,
  onInspectPod,
}: {
  enabledClusters: Cluster[];
  activeCluster: Cluster;
  onSelectCluster: (id: string) => void;
  telemetry: FocusedClusterTelemetry | null;
  loading: boolean;
  canReadWorkloads: boolean;
  canReadResources: boolean;
  onInspectPod: (pod: { name: string; namespace: string; tab: PodDetailTab }) => void;
}) {
  const { t } = useTranslation();
  const cid = activeCluster.id;
  const nsQuery = `?cluster=${encodeURIComponent(cid)}&namespace=${ALL_NAMESPACES}`;

  const tiles: Array<{
    key: string;
    label: string;
    to: string;
    icon: ComponentType<{ className?: string }>;
    iconClass: string;
    total: number | undefined;
    subtext: string;
    abnormal?: number;
  }> = [
    ...(canReadWorkloads
      ? [
          {
            key: 'deployments',
            label: 'Deployment',
            to: `${ROUTE_PATHS.DEPLOYMENTS}${nsQuery}`,
            icon: Layers,
            iconClass: 'text-indigo-600 dark:text-indigo-400',
            total: telemetry?.deployments?.total,
            subtext: telemetry?.deployments
              ? t('overview.resourceReadyOf', { ready: telemetry.deployments.healthy, total: telemetry.deployments.total })
              : '—',
            abnormal: telemetry?.deployments?.abnormal,
          },
          {
            key: 'statefulsets',
            label: 'StatefulSet',
            to: `${ROUTE_PATHS.STATEFULSETS}${nsQuery}`,
            icon: Database,
            iconClass: 'text-violet-600 dark:text-violet-400',
            total: telemetry?.statefulsets?.total,
            subtext: telemetry?.statefulsets
              ? t('overview.resourceReadyOf', { ready: telemetry.statefulsets.healthy, total: telemetry.statefulsets.total })
              : '—',
            abnormal: telemetry?.statefulsets?.abnormal,
          },
          {
            key: 'daemonsets',
            label: 'DaemonSet',
            to: `${ROUTE_PATHS.DAEMONSETS}${nsQuery}`,
            icon: Cpu,
            iconClass: 'text-cyan-600 dark:text-cyan-400',
            total: telemetry?.daemonsets?.total,
            subtext: telemetry?.daemonsets
              ? t('overview.resourceReadyOf', { ready: telemetry.daemonsets.healthy, total: telemetry.daemonsets.total })
              : '—',
            abnormal: telemetry?.daemonsets?.abnormal,
          },
          {
            key: 'pods',
            label: 'Pod',
            to: `${ROUTE_PATHS.PODS}${nsQuery}`,
            icon: Box,
            iconClass: 'text-emerald-600 dark:text-emerald-400',
            total: telemetry?.pods?.total,
            subtext: telemetry?.pods
              ? t('overview.resourceRunningOf', { running: telemetry.pods.healthy, total: telemetry.pods.total })
              : '—',
            abnormal: telemetry?.pods?.abnormal,
          },
        ]
      : []),
    ...(canReadResources
      ? [
          {
            key: 'services',
            label: 'Service',
            to: `${ROUTE_PATHS.SERVICES}${nsQuery}`,
            icon: Network,
            iconClass: 'text-sky-600 dark:text-sky-400',
            total: telemetry?.services?.total,
            subtext: telemetry?.services ? t('overview.resourceTotal', { total: telemetry.services.total }) : '—',
          },
          {
            key: 'pvcs',
            label: 'PVC',
            to: `${ROUTE_PATHS.PVCS}${nsQuery}`,
            icon: HardDrive,
            iconClass: 'text-amber-600 dark:text-amber-400',
            total: telemetry?.pvcs?.total,
            subtext: telemetry?.pvcs
              ? t('overview.resourceBoundOf', { bound: telemetry.pvcs.healthy, total: telemetry.pvcs.total })
              : '—',
            abnormal: telemetry?.pvcs?.abnormal,
          },
        ]
      : []),
  ];

  const attentionPods = telemetry?.attentionPods ?? [];

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 space-y-0 border-b pb-3.5 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="text-base">{t('overview.workloadPanorama')}</CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">{t('overview.workloadPanoramaHint')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {enabledClusters.length > 1 && (
            <Select value={activeCluster.id} onValueChange={onSelectCluster}>
              <SelectTrigger className="h-8 w-44 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {enabledClusters.map((c) => (
                  <SelectItem key={c.id} value={c.id} className="text-xs">
                    {c.name} ({c.code})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          {canReadWorkloads && (
            <Button variant="ghost" size="sm" asChild className="h-8 text-xs">
              <Link to={`${ROUTE_PATHS.PODS}${nsQuery}`}>
                {t('overview.viewAllPods')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
              </Link>
            </Button>
          )}
        </div>
      </CardHeader>

      <CardContent className="space-y-4 pt-4">
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
          {tiles.map((tile) => {
            const Icon = tile.icon;
            const hasAbnormal = (tile.abnormal ?? 0) > 0;
            return (
              <Link
                key={tile.key}
                to={tile.to}
                className={`group flex flex-col justify-between rounded-lg border p-3 transition-colors hover:border-primary/40 hover:bg-accent/30 ${
                  hasAbnormal ? 'border-amber-500/40 bg-amber-500/[0.04]' : 'bg-muted/15'
                }`}
              >
                <div className="flex items-center justify-between gap-1">
                  <span className="truncate text-xs font-medium text-muted-foreground group-hover:text-foreground">
                    {tile.label}
                  </span>
                  <Icon className={`h-3.5 w-3.5 shrink-0 ${tile.iconClass}`} />
                </div>
                <div className="mt-2 flex items-baseline justify-between gap-1">
                  <span className="text-xl font-bold tabular-nums">
                    {loading && tile.total === undefined ? '—' : (tile.total ?? 0)}
                  </span>
                  {hasAbnormal && (
                    <Badge variant="outline" className="h-4 border-amber-500/45 bg-amber-500/10 px-1 font-mono text-[10px] text-amber-700 dark:text-amber-300">
                      {t('overview.abnormalTag', { count: tile.abnormal })}
                    </Badge>
                  )}
                </div>
                <div className="mt-1 truncate text-[11px] text-muted-foreground tabular-nums">{tile.subtext}</div>
              </Link>
            );
          })}
        </div>

        {canReadWorkloads && (
          <div className="space-y-2.5 border-t pt-3.5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-xs font-semibold text-foreground">
                <AlertTriangle className={`h-3.5 w-3.5 ${attentionPods.some(isAbnormalPod) ? 'text-amber-500' : 'text-muted-foreground'}`} />
                <span>{t('overview.attentionPods')}</span>
                {attentionPods.length > 0 && (
                  <Badge variant="secondary" className="h-5 px-1.5 font-mono text-[10px]">
                    {t('overview.attentionPodsCount', { count: attentionPods.length })}
                  </Badge>
                )}
              </div>
            </div>

            {loading && !telemetry ? (
              <div className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
            ) : attentionPods.length === 0 ? (
              <div className="flex items-center gap-2 rounded-lg border border-emerald-500/25 bg-emerald-500/[0.05] px-3.5 py-2.5 text-xs text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4 shrink-0" />
                <span>{t('overview.allPodsHealthy')}</span>
              </div>
            ) : (
              <div className="divide-y rounded-lg border">
                {attentionPods.map((pod) => {
                  const s = (pod.status || 'unknown').toLowerCase();
                  return (
                    <div key={`${pod.namespace}/${pod.name}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs transition-colors hover:bg-muted/30">
                      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() => onInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}
                          className="max-w-full truncate font-mono font-medium text-foreground hover:text-primary hover:underline"
                        >
                          {pod.name}
                        </button>
                        <Badge variant="secondary" className="font-mono text-[10px] font-normal">{pod.namespace}</Badge>
                        <StatusBadge status={s} dot label={t(`pods.status.${s}`, { defaultValue: pod.status })} />
                        <span className={`font-mono text-[11px] tabular-nums ${pod.restarts > 0 ? 'font-semibold text-amber-600 dark:text-amber-400' : 'text-muted-foreground'}`}>
                          {t('pods.columns.restarts')}: {pod.restarts}
                        </span>
                        {pod.node_name && (
                          <span className="hidden font-mono text-[11px] text-muted-foreground sm:inline">· {pod.node_name}</span>
                        )}
                      </div>
                      <div className="flex shrink-0 items-center gap-1">
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[11px]"
                          onClick={() => onInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'logs' })}
                        >
                          <Terminal className="mr-1 h-3 w-3" />{t('pods.actions.logs')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[11px]"
                          onClick={() => onInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}
                        >
                          <Eye className="mr-1 h-3 w-3" />{t('pods.actions.detail')}
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function WarningEventsCard({
  clusterId,
  events,
  loading,
}: {
  clusterId: string;
  events: K8sEventItem[];
  loading: boolean;
}) {
  const { t } = useTranslation();

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3">
        <div className="flex items-center gap-2">
          <CardTitle className="text-base">{t('overview.warningEvents')}</CardTitle>
          {events.length > 0 && (
            <Badge variant="outline" className="h-5 border-amber-500/45 bg-amber-500/10 px-1.5 font-mono text-[10px] text-amber-700 dark:text-amber-300">
              {events.length}
            </Badge>
          )}
        </div>
        <Button variant="ghost" size="sm" asChild className="h-7 px-2 text-xs">
          <Link to={`${ROUTE_PATHS.EVENTS}?cluster=${encodeURIComponent(clusterId)}`}>
            {t('overview.viewEventCenter')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        {loading && events.length === 0 ? (
          <div className="py-8 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
        ) : events.length === 0 ? (
          <div className="flex items-center gap-2 px-4 py-5 text-xs text-emerald-700 dark:text-emerald-300">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            <span>{t('overview.noWarningEvents')}</span>
          </div>
        ) : (
          <div className="max-h-72 divide-y overflow-y-auto">
            {events.map((ev, idx) => (
              <div key={`${ev.namespace}:${ev.name}:${ev.last_seen}:${idx}`} className="space-y-1 px-4 py-2.5 text-xs hover:bg-muted/25">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span className="truncate font-mono font-semibold text-amber-700 dark:text-amber-400">{ev.reason}</span>
                    <Badge variant="outline" className="h-4 shrink-0 px-1 font-mono text-[10px]">×{ev.count}</Badge>
                  </div>
                  <span className="shrink-0 font-mono text-[10px] text-muted-foreground tabular-nums">
                    {formatDateTime(ev.last_seen)}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                  <Badge variant="secondary" className="h-4 px-1 text-[10px] font-normal">{ev.involved_kind}</Badge>
                  <span className="truncate">{ev.involved_name}</span>
                  {ev.namespace && <span className="text-[10px] opacity-80">({ev.namespace})</span>}
                </div>
                <p className="line-clamp-2 text-[11px] leading-relaxed text-muted-foreground">{ev.message}</p>
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function RecentTasksCard({ tasks, loading }: { tasks: AsyncTask[]; loading: boolean }) {
  const { t } = useTranslation();

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3">
        <CardTitle className="text-base">{t('overview.recentTasks')}</CardTitle>
        <Button variant="ghost" size="sm" asChild className="h-7 px-2 text-xs">
          <Link to={ROUTE_PATHS.TASKS}>
            {t('overview.viewTaskCenter')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        {loading && tasks.length === 0 ? (
          <div className="py-6 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
        ) : tasks.length === 0 ? (
          <div className="px-4 py-5 text-center text-xs text-muted-foreground">{t('overview.noRecentTasks')}</div>
        ) : (
          <div className="divide-y">
            {tasks.map((task) => (
              <Link key={task.id} to={ROUTE_PATHS.TASKS} className="block space-y-1.5 px-4 py-2.5 text-xs transition-colors hover:bg-muted/25">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-mono font-medium text-foreground">{task.type}</span>
                  <StatusBadge status={task.status} label={t(`tasks.statuses.${task.status}`, { defaultValue: task.status })} />
                </div>
                <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                  <span className="truncate font-mono">{task.target || '—'}</span>
                  <span className="shrink-0 tabular-nums">{formatDateTime(task.created_at)}</span>
                </div>
                {(task.status === 'running' || task.status === 'pending') && (
                  <div className="flex items-center gap-2">
                    <Progress value={task.progress} className="h-1 flex-1" />
                    <span className="font-mono text-[10px] text-muted-foreground tabular-nums">{task.progress}%</span>
                  </div>
                )}
              </Link>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function QuickOpsHubCard({ clusterId }: { clusterId?: string }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  if (!identity) return null;

  const cq = clusterId ? `?cluster=${encodeURIComponent(clusterId)}` : '';
  const cnsq = clusterId ? `?cluster=${encodeURIComponent(clusterId)}&namespace=${ALL_NAMESPACES}` : '';

  const shortcuts: Array<{
    key: string;
    label: string;
    to: string;
    icon: ComponentType<{ className?: string }>;
    tone: string;
    visible: boolean;
  }> = [
    { key: 'nodes', label: t('nodes.nav'), to: `${ROUTE_PATHS.NODES}${cq}`, icon: Server, tone: 'bg-sky-500/10 text-sky-600 dark:text-sky-400', visible: can(identity, 'clusters.read') },
    { key: 'pods', label: t('pods.nav'), to: `${ROUTE_PATHS.PODS}${cnsq}`, icon: Box, tone: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400', visible: can(identity, 'workloads.read') },
    { key: 'deployments', label: t('workloads.pages.deployments.nav'), to: `${ROUTE_PATHS.DEPLOYMENTS}${cnsq}`, icon: Layers, tone: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400', visible: can(identity, 'workloads.read') },
    { key: 'events', label: t('eventsCenter.nav'), to: `${ROUTE_PATHS.EVENTS}${cq}`, icon: Activity, tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400', visible: can(identity, 'clusters.read') },
    { key: 'crds', label: t('crds.nav'), to: `${ROUTE_PATHS.CRDS}${cq}`, icon: Puzzle, tone: 'bg-violet-500/10 text-violet-600 dark:text-violet-400', visible: can(identity, 'resources.read') },
    { key: 'helm', label: t('helm.nav'), to: `${ROUTE_PATHS.HELM_RELEASES}${cnsq}`, icon: Package, tone: 'bg-cyan-500/10 text-cyan-600 dark:text-cyan-400', visible: can(identity, 'resources.read') },
    { key: 'k8sRbac', label: t('k8sRbac.nav'), to: `${ROUTE_PATHS.K8S_RBAC}${cq}`, icon: ShieldCheck, tone: 'bg-rose-500/10 text-rose-600 dark:text-rose-400', visible: can(identity, 'clusters.read') },
    { key: 'audits', label: t('rbac.audits'), to: ROUTE_PATHS.AUDITS, icon: ScrollText, tone: 'bg-slate-500/10 text-slate-600 dark:text-slate-400', visible: can(identity, 'rbac.audit.read') },
  ].filter((item) => item.visible);

  if (shortcuts.length === 0) return null;

  return (
    <Card>
      <CardHeader className="border-b pb-3">
        <CardTitle className="text-base">{t('overview.quickOpsHub')}</CardTitle>
        <p className="text-xs text-muted-foreground">{t('overview.quickOpsHint')}</p>
      </CardHeader>
      <CardContent className="grid grid-cols-2 gap-2 pt-3.5">
        {shortcuts.map((item) => {
          const Icon = item.icon;
          return (
            <Link
              key={item.key}
              to={item.to}
              className="flex items-center gap-2.5 rounded-lg border bg-muted/15 px-3 py-2 text-xs font-medium transition-colors hover:border-primary/40 hover:bg-accent/40"
            >
              <span className={`flex size-7 shrink-0 items-center justify-center rounded-md ${item.tone}`}>
                <Icon className="h-3.5 w-3.5" />
              </span>
              <span className="truncate">{item.label}</span>
            </Link>
          );
        })}
      </CardContent>
    </Card>
  );
}

export default function Overview() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canReadClusters = can(identity, 'clusters.read');
  const canWriteClusters = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canWriteWorkloads = can(identity, 'workloads.write');
  const canReadResources = can(identity, 'resources.read');

  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedClusterId, setSelectedClusterId] = useState('');
  const [refreshTick, setRefreshTick] = useState(0);
  const [telemetry, setTelemetry] = useState<FocusedClusterTelemetry | null>(null);
  const [telemetryLoading, setTelemetryLoading] = useState(false);
  const [tasks, setTasks] = useState<AsyncTask[]>([]);
  const [tasksLoading, setTasksLoading] = useState(false);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string; tab: PodDetailTab } | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);

  const clustersResult = useRemote<ClusterListResult>(canReadClusters ? '/clusters' : null, { page: 1, page_size: 20 });
  const clusters = useMemo(() => clustersResult.data?.items ?? [], [clustersResult.data]);
  const enabledClusters = useMemo(() => clusters.filter((c) => c.enabled), [clusters]);

  const activeCluster = useMemo(() => {
    if (selectedClusterId) {
      const found = enabledClusters.find((c) => c.id === selectedClusterId);
      if (found) return found;
    }
    return enabledClusters.find((c) => c.status === 'ready') ?? enabledClusters[0] ?? null;
  }, [enabledClusters, selectedClusterId]);

  const activeClusterId = activeCluster?.id ?? '';

  useEffect(() => {
    if (!canReadClusters) return;
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setTasksLoading(true);
      try {
        const res = await tasksApi.list({ page: 1, page_size: 5 });
        if (active) setTasks(res.items ?? []);
      } catch {
        if (active) setTasks([]);
      } finally {
        if (active) setTasksLoading(false);
      }
    });
    return () => { active = false; };
  }, [canReadClusters, refreshTick]);

  useEffect(() => {
    if (!canReadClusters || !activeClusterId) {
      queueMicrotask(() => setTelemetry(null));
      return;
    }
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setTelemetryLoading(true);
      try {
        const [depRes, stsRes, dsRes, podRes, svcRes, pvcRes, evRes] = await Promise.all([
          canReadWorkloads
            ? k8sResourcesApi.listWorkloads(activeClusterId, ALL_NAMESPACES, 'deployments', { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          canReadWorkloads
            ? k8sResourcesApi.listWorkloads(activeClusterId, ALL_NAMESPACES, 'statefulsets', { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          canReadWorkloads
            ? k8sResourcesApi.listWorkloads(activeClusterId, ALL_NAMESPACES, 'daemonsets', { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          canReadWorkloads
            ? k8sResourcesApi.listPods(activeClusterId, ALL_NAMESPACES, { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          canReadResources
            ? k8sResourcesApi.listServices(activeClusterId, ALL_NAMESPACES, { page: 1, page_size: 1 }).catch(() => null)
            : Promise.resolve(null),
          canReadResources
            ? k8sResourcesApi.listPVCs(activeClusterId, ALL_NAMESPACES, { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          clustersApi.listClusterEvents(activeClusterId, { type: 'Warning', page: 1, page_size: 8 }).catch(() => null),
        ]);

        if (!active) return;
        const pvcItems = pvcRes?.items ?? [];
        const boundPvcs = pvcItems.filter((p) => p.status === 'Bound').length;
        const abnormalPvcs = pvcItems.filter((p) => p.status !== 'Bound').length;

        setTelemetry({
          deployments: depRes ? summarizeWorkloads(depRes.items ?? [], depRes.total) : undefined,
          statefulsets: stsRes ? summarizeWorkloads(stsRes.items ?? [], stsRes.total) : undefined,
          daemonsets: dsRes ? summarizeWorkloads(dsRes.items ?? [], dsRes.total) : undefined,
          pods: podRes ? summarizePods(podRes.items ?? [], podRes.total) : undefined,
          services: svcRes ? { total: svcRes.total } : undefined,
          pvcs: pvcRes ? { total: pvcRes.total, healthy: boundPvcs, abnormal: abnormalPvcs } : undefined,
          attentionPods: podRes ? pickAttentionPods(podRes.items ?? []) : [],
          warningEvents: evRes?.items ?? [],
        });
      } finally {
        if (active) setTelemetryLoading(false);
      }
    });
    return () => { active = false; };
  }, [canReadClusters, canReadWorkloads, canReadResources, activeClusterId, refreshTick]);

  const handleRefreshAll = useCallback(() => {
    clustersResult.reload();
    setRefreshTick((v) => v + 1);
  }, [clustersResult]);

  if (!identity) return null;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('app.overview')}
        description={canReadClusters ? t('overview.subtitle') : t('rbac.welcome', { name: identity.user.display_name || identity.user.username })}
      >
        {canReadClusters && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={handleRefreshAll} />
            <Button variant="outline" size="sm" onClick={handleRefreshAll} disabled={clustersResult.loading || telemetryLoading}>
              <RefreshCw className={`mr-1.5 h-4 w-4 ${clustersResult.loading || telemetryLoading ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
            {canWriteWorkloads && activeClusterId && (
              <Button variant="outline" size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
              </Button>
            )}
            <Button size="sm" asChild>
              <Link to={ROUTE_PATHS.CLUSTERS}>
                <Server className="mr-1.5 h-4 w-4" />{t('clusters.nav')}
              </Link>
            </Button>
          </div>
        )}
      </PageHeader>

      {canReadClusters ? (
        <>
          <ClusterKpiGrid summary={clustersResult.data?.summary ?? EMPTY_SUMMARY} />

          <div className="grid gap-5 @4xl:grid-cols-12">
            <div className="space-y-5 @4xl:col-span-8">
              <ClusterInventoryCard
                clusters={clusters}
                error={clustersResult.error}
                onRetry={clustersResult.reload}
                canWrite={canWriteClusters}
                canReadWorkloads={canReadWorkloads}
                canReadNamespaces={canReadNamespaces}
                focusedClusterId={activeClusterId}
                onSelectCluster={setSelectedClusterId}
              />

              {activeCluster && (canReadWorkloads || canReadResources) && (
                <FocusedClusterWorkloadCard
                  enabledClusters={enabledClusters}
                  activeCluster={activeCluster}
                  onSelectCluster={setSelectedClusterId}
                  telemetry={telemetry}
                  loading={telemetryLoading}
                  canReadWorkloads={canReadWorkloads}
                  canReadResources={canReadResources}
                  onInspectPod={setInspectPod}
                />
              )}
            </div>

            <div className="space-y-5 @4xl:col-span-4">
              {activeClusterId && (
                <WarningEventsCard
                  clusterId={activeClusterId}
                  events={telemetry?.warningEvents ?? []}
                  loading={telemetryLoading}
                />
              )}
              <RecentTasksCard tasks={tasks} loading={tasksLoading} />
              <QuickOpsHubCard clusterId={activeClusterId || undefined} />
            </div>
          </div>

          <PodDetailSheet
            open={Boolean(inspectPod)}
            clusterId={activeClusterId}
            namespace={inspectPod?.namespace ?? ''}
            podName={inspectPod?.name ?? ''}
            initialTab={inspectPod?.tab ?? 'info'}
            onOpenChange={(o) => { if (!o) setInspectPod(null); }}
            onUpdated={handleRefreshAll}
          />

          <ApplyYamlDialog
            open={applyOpen}
            clusterId={activeClusterId}
            onOpenChange={setApplyOpen}
            onApplied={handleRefreshAll}
          />
        </>
      ) : (
        <RbacFallbackOverview />
      )}
    </div>
  );
}
