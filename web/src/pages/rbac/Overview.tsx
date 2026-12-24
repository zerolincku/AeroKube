import { useCallback, useEffect, useMemo, useState, type ComponentType } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Activity, AlertTriangle, ArrowRight, Box, CheckCircle2, ChevronDown, ChevronUp,
  FileCode2, KeyRound, Layers, Plus, RefreshCw, Rocket, ScrollText, Server,
  ShieldCheck, Sparkles, Terminal, Users,
} from 'lucide-react';
import { can, type Page, type Resource } from '@/api/modules/rbac';
import { clustersApi, type Cluster, type ClusterListResult, type ClusterOverviewSummary } from '@/api/modules/clusters';
import { k8sResourcesApi, type K8sEventItem, type PodItem } from '@/api/modules/k8sResources';
import { namespacesApi } from '@/api/modules/namespaces';
import { tasksApi, type AsyncTask } from '@/api/modules/tasks';
import { useStore } from '@/store/useStore';
import { useRemote } from '@/hooks/use-remote';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { ErrorNotice, PageHeader } from '@/components/rbac/shared';
import { ROUTE_PATHS } from '@/config/paths';
import { buildClusterDiagnoseLaunch, buildPodDiagnoseLaunch } from '@/lib/ai-diagnose';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { AutoRefreshControl, type AutoRefreshInterval } from '@/components/k8s/K8sPrimitives';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { PodDetailSheet, type PodDetailTab } from '@/components/resource-actions/PodDetailSheet';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { ClusterEnvBadge, ClusterKpiGrid, ClusterOnboardingCard } from '@/components/clusters/cluster-ui';
import { useHasGlobalScopeBar } from '@/components/clusters/TopNavScopeContext';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { StatusBadge } from '@/components/ui/status-badge';

const ALL_CLUSTERS_SCOPE = '__all__';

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

interface SingleClusterTelemetry {
  deployments?: ResourceCountStat;
  pods?: ResourceCountStat;
  attentionPods: PodItem[];
  warningEvents: K8sEventItem[];
  warningEventTotal: number;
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

// ---- Fallback panel for RBAC-only users without clusters.read ----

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

// ---- Single-Cluster Focused View (Calm 3-Row Layout) ----

function SingleClusterOverview({
  cluster,
  telemetry,
  loading,
  canReadWorkloads,
  canWriteWorkloads,
  canUseAI,
  onOpenWizard,
  onOpenApplyYaml,
  onInspectPod,
  onDiagnosePod,
}: {
  cluster: Cluster;
  telemetry: SingleClusterTelemetry | null;
  loading: boolean;
  canReadWorkloads: boolean;
  canWriteWorkloads: boolean;
  canUseAI: boolean;
  onOpenWizard: () => void;
  onOpenApplyYaml: () => void;
  onInspectPod: (pod: { name: string; namespace: string; tab: PodDetailTab }) => void;
  onDiagnosePod: (pod: { name: string; namespace: string }) => void;
}) {
  const { t } = useTranslation();
  const cid = cluster.id;
  const nsQuery = `?cluster=${encodeURIComponent(cid)}&namespace=${ALL_NAMESPACES}`;
  const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';

  const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
  const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);
  const nodeHealthPct = cluster.node_count > 0 ? Math.round((cluster.node_ready_count / cluster.node_count) * 100) : 0;
  const unreadyNodes = Math.max(0, cluster.node_count - cluster.node_ready_count);

  const podTotal = telemetry?.pods?.total ?? cluster.pod_count;
  const podHealthy = telemetry?.pods?.healthy ?? cluster.pod_count;
  const podAbnormal = telemetry?.pods?.abnormal ?? 0;
  const podHealthyPct = podTotal > 0 ? Math.round((podHealthy / podTotal) * 100) : 100;

  const depTotal = telemetry?.deployments?.total;
  const depHealthy = telemetry?.deployments?.healthy ?? 0;
  const depAbnormal = telemetry?.deployments?.abnormal ?? 0;

  const warningCount = telemetry?.warningEventTotal ?? telemetry?.warningEvents.length ?? 0;
  const attentionPods = telemetry?.attentionPods ?? [];
  const warningEvents = telemetry?.warningEvents ?? [];

  const kpiCards: Array<{
    key: string;
    label: string;
    value: string;
    subtext: string;
    subTone: 'ok' | 'warn' | 'muted';
    to: string;
    icon: ComponentType<{ className?: string }>;
  }> = [
    {
      key: 'nodes',
      label: t('clusters.columns.nodes'),
      value: `${cluster.node_ready_count} / ${cluster.node_count}`,
      subtext: unreadyNodes > 0 ? t('overview.nodesUnready', { count: unreadyNodes }) : t('overview.allNodesReady'),
      subTone: unreadyNodes > 0 ? 'warn' : 'ok',
      to: `${ROUTE_PATHS.NODES}?cluster=${encodeURIComponent(cid)}`,
      icon: Server,
    },
    {
      key: 'deployments',
      label: t('workloads.pages.deployments.nav'),
      value: loading && depTotal === undefined ? '—' : String(depTotal ?? 0),
      subtext: depTotal === undefined
        ? '—'
        : depAbnormal > 0
          ? `${depHealthy} ${t('clusters.status.ready')} · ${t('overview.abnormalTag', { count: depAbnormal })}`
          : t('overview.resourceReadyOf', { ready: depHealthy, total: depTotal }),
      subTone: depAbnormal > 0 ? 'warn' : 'ok',
      to: `${ROUTE_PATHS.DEPLOYMENTS}${nsQuery}`,
      icon: Layers,
    },
    {
      key: 'pods',
      label: t('pods.nav'),
      value: loading && !telemetry ? String(cluster.pod_count) : String(podTotal),
      subtext: podAbnormal > 0
        ? `${podHealthy} ${t('workloads.status.running')} · ${t('overview.abnormalTag', { count: podAbnormal })}`
        : t('overview.resourceRunningOf', { running: podHealthy, total: podTotal }),
      subTone: podAbnormal > 0 ? 'warn' : 'ok',
      to: `${ROUTE_PATHS.PODS}${nsQuery}`,
      icon: Box,
    },
    {
      key: 'events',
      label: t('overview.warningEvents'),
      value: loading && !telemetry ? '—' : String(warningCount),
      subtext: warningCount > 0 ? t('overview.warningEventsShort') : t('overview.noWarningsShort'),
      subTone: warningCount > 0 ? 'warn' : 'ok',
      to: `${ROUTE_PATHS.EVENTS}?cluster=${encodeURIComponent(cid)}`,
      icon: Activity,
    },
  ];

  return (
    <div className="space-y-5">
      {/* Row 1: Compute & Health Hero + Guided Deploy Card */}
      <div className="grid gap-5 @4xl:grid-cols-12">
        <Card className="@4xl:col-span-8">
          <CardContent className="flex h-full flex-col justify-between gap-5 p-5">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="min-w-0 space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  <Link to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`} className="text-base font-semibold text-primary hover:text-primary/80 hover:underline">
                    {cluster.name}
                  </Link>
                  <ClusterEnvBadge environment={cluster.environment} />
                  <StatusBadge status={effectiveStatus} dot label={t(`clusters.status.${effectiveStatus}`)} />
                </div>
                <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                  <span className="font-mono">{cluster.code}</span>
                  {cluster.kubernetes_version && <><span>·</span><span className="font-mono">{cluster.kubernetes_version}</span></>}
                  {cluster.api_latency_ms > 0 && <><span>·</span><span className="font-mono tabular-nums">API {cluster.api_latency_ms}ms</span></>}
                  {cluster.namespace_count > 0 && <><span>·</span><span className="tabular-nums">{t('namespaces.nav')}: {cluster.namespace_count}</span></>}
                </div>
                {cluster.enabled && (cluster.status === 'degraded' || cluster.status === 'unreachable') && cluster.status_message && (
                  <p className="truncate text-xs text-amber-700 dark:text-amber-400" title={cluster.status_message}>
                    <AlertTriangle className="mr-1 inline h-3.5 w-3.5 align-text-bottom" />
                    {cluster.status_message}
                  </p>
                )}
              </div>
              <div className="shrink-0 text-right">
                <div className={`text-3xl font-bold tracking-tight tabular-nums ${nodeHealthPct === 100 ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}`}>
                  {nodeHealthPct}%
                </div>
                <div className="text-[11px] text-muted-foreground">{t('overview.healthScore')}</div>
              </div>
            </div>

            <div className="grid gap-4 border-t pt-4 sm:grid-cols-3">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-muted-foreground">CPU</span>
                  <span className="font-semibold tabular-nums">{cpuPct}%</span>
                </div>
                <Progress value={cpuPct} variant={progressVariantForPercent(cpuPct)} className="h-2" />
                <div className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {formatCPUMilli(cluster.cpu_requested_milli)} / {formatCPUMilli(cluster.cpu_allocatable_milli)}
                </div>
              </div>
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-muted-foreground">{t('nodes.detail.memory')}</span>
                  <span className="font-semibold tabular-nums">{memPct}%</span>
                </div>
                <Progress value={memPct} variant={progressVariantForPercent(memPct)} className="h-2" />
                <div className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {formatBytes(cluster.memory_requested_bytes)} / {formatBytes(cluster.memory_allocatable_bytes)}
                </div>
              </div>
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-muted-foreground">Pod</span>
                  <span className="font-semibold tabular-nums">{podHealthyPct}%</span>
                </div>
                <Progress value={podHealthyPct} variant={podAbnormal > 0 ? 'warning' : 'default'} className="h-2" />
                <div className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {podHealthy} / {podTotal} {t('workloads.status.running')}
                </div>
              </div>
            </div>
          </CardContent>
        </Card>

        <Card className="@4xl:col-span-4">
          <CardContent className="flex h-full flex-col justify-between gap-4 p-5">
            <div className="space-y-2">
              <span className="inline-flex size-9 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <Rocket className="h-4.5 w-4.5" />
              </span>
              <h3 className="text-base font-semibold">{t('overview.quickDeployTitle')}</h3>
              <p className="text-xs leading-relaxed text-muted-foreground">{t('overview.quickDeployDesc')}</p>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
              {canWriteWorkloads ? (
                <>
                  <Button type="button" variant="outline" size="sm" onClick={onOpenApplyYaml}>
                    <FileCode2 className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.applyYaml.button')}
                  </Button>
                  <Button type="button" size="sm" onClick={onOpenWizard}>
                    <Plus className="mr-1.5 h-3.5 w-3.5" />{t('overview.startDeploy')}
                  </Button>
                </>
              ) : (
                <Button variant="outline" size="sm" asChild className="w-full">
                  <Link to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`}>
                    {t('clusters.actions.viewDetail')}<ArrowRight className="ml-1.5 h-3.5 w-3.5" />
                  </Link>
                </Button>
              )}
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Row 2: 4 Clean Minimalist KPI Cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {kpiCards.map((card) => {
          const Icon = card.icon;
          return (
            <Link key={card.key} to={card.to} className="group block">
              <Card className="h-full transition-colors group-hover:border-primary/40">
                <CardContent className="p-4">
                  <div className="flex items-center justify-between text-xs text-muted-foreground">
                    <span>{card.label}</span>
                    <Icon className="h-4 w-4 text-muted-foreground/70 transition-colors group-hover:text-primary" />
                  </div>
                  <div className="mt-2.5 text-2xl font-bold tracking-tight tabular-nums">{card.value}</div>
                  <div className={`mt-1.5 text-xs ${
                    card.subTone === 'warn'
                      ? 'font-medium text-amber-600 dark:text-amber-400'
                      : card.subTone === 'ok'
                        ? 'text-emerald-600 dark:text-emerald-400'
                        : 'text-muted-foreground'
                  }`}>
                    {card.subtext}
                  </div>
                </CardContent>
              </Card>
            </Link>
          );
        })}
      </div>

      {/* Row 3: Attention Pods (7 cols) + Recent Warning Events (5 cols) */}
      <div className="grid gap-5 @4xl:grid-cols-12">
        {canReadWorkloads && (
          <Card className="@4xl:col-span-7">
            <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3">
              <div className="flex items-center gap-2">
                <CardTitle className="text-base">{t('overview.attentionPods')}</CardTitle>
                {attentionPods.length > 0 && (
                  <Badge variant="secondary" className="h-5 px-1.5 font-mono text-[10px]">
                    {attentionPods.length}
                  </Badge>
                )}
              </div>
              <Button variant="ghost" size="sm" asChild className="h-7 px-2 text-xs">
                <Link to={`${ROUTE_PATHS.PODS}${nsQuery}`}>
                  {t('overview.viewAllPods')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
                </Link>
              </Button>
            </CardHeader>
            <CardContent className="p-0">
              {loading && !telemetry ? (
                <div className="py-10 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
              ) : attentionPods.length === 0 ? (
                <div className="flex items-center gap-2.5 px-5 py-8 text-sm text-emerald-700 dark:text-emerald-300">
                  <CheckCircle2 className="h-4.5 w-4.5 shrink-0" />
                  <span>{t('overview.allPodsHealthy')}</span>
                </div>
              ) : (
                <div className="divide-y">
                  {attentionPods.map((pod) => {
                    const s = (pod.status || 'unknown').toLowerCase();
                    return (
                      <div key={`${pod.namespace}/${pod.name}`} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-xs transition-colors hover:bg-muted/25">
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              onClick={() => onInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}
                              className="max-w-full cursor-pointer truncate font-mono font-medium text-primary hover:text-primary/80 hover:underline"
                            >
                              {pod.name}
                            </button>
                            <StatusBadge status={s} dot label={t(`pods.status.${s}`, { defaultValue: pod.status })} />
                          </div>
                          <div className="flex flex-wrap items-center gap-x-2 text-[11px] text-muted-foreground">
                            <span className="font-mono">{pod.namespace}</span>
                            <span>·</span>
                            <span className={`font-mono tabular-nums ${pod.restarts > 0 ? 'font-medium text-amber-600 dark:text-amber-400' : ''}`}>
                              {t('pods.columns.restarts')}: {pod.restarts}
                            </span>
                            {pod.node_name && <><span>·</span><span className="font-mono">{pod.node_name}</span></>}
                          </div>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 px-2 text-xs"
                            onClick={() => onInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'logs' })}
                          >
                            <Terminal className="mr-1 h-3.5 w-3.5" />{t('pods.actions.logs')}
                          </Button>
                          {canUseAI && (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-7 px-2 text-xs text-indigo-700 hover:bg-indigo-500/10 hover:text-indigo-800 dark:text-indigo-300"
                              onClick={() => onDiagnosePod({ name: pod.name, namespace: pod.namespace })}
                            >
                              <Sparkles className="mr-1 h-3.5 w-3.5" />{t('ai.aiDiagnose')}
                            </Button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </CardContent>
          </Card>
        )}

        <Card className={canReadWorkloads ? '@4xl:col-span-5' : '@4xl:col-span-12'}>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3">
            <div className="flex items-center gap-2">
              <CardTitle className="text-base">{t('overview.warningEvents')}</CardTitle>
              {warningCount > 0 && (
                <Badge variant="outline" className="h-5 border-amber-500/45 bg-amber-500/10 px-1.5 font-mono text-[10px] text-amber-700 dark:text-amber-300">
                  {warningCount}
                </Badge>
              )}
            </div>
            <Button variant="ghost" size="sm" asChild className="h-7 px-2 text-xs">
              <Link to={`${ROUTE_PATHS.EVENTS}?cluster=${encodeURIComponent(cid)}`}>
                {t('overview.viewEventCenter')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
              </Link>
            </Button>
          </CardHeader>
          <CardContent className="p-0">
            {loading && !telemetry ? (
              <div className="py-10 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
            ) : warningEvents.length === 0 ? (
              <div className="flex items-center gap-2.5 px-5 py-8 text-sm text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4.5 w-4.5 shrink-0" />
                <span>{t('overview.noWarningEvents')}</span>
              </div>
            ) : (
              <div className="divide-y">
                {warningEvents.slice(0, 5).map((ev, idx) => (
                  <div key={`${ev.namespace}:${ev.name}:${ev.last_seen}:${idx}`} className="space-y-1 px-4 py-3 text-xs hover:bg-muted/25">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span className="h-2 w-2 shrink-0 rounded-full bg-amber-500" />
                        <span className="truncate font-mono font-semibold text-foreground">{ev.reason}</span>
                        {ev.count > 1 && <span className="shrink-0 font-mono text-[10px] text-muted-foreground">×{ev.count}</span>}
                      </div>
                      <span className="shrink-0 font-mono text-[10px] text-muted-foreground tabular-nums">
                        {formatDateTime(ev.last_seen)}
                      </span>
                    </div>
                    <div className="truncate pl-3.5 font-mono text-[11px] text-muted-foreground">
                      {ev.involved_kind}/{ev.involved_name}{ev.namespace ? ` (${ev.namespace})` : ''}
                    </div>
                    <p className="line-clamp-2 pl-3.5 text-[11px] leading-relaxed text-muted-foreground">{ev.message}</p>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

// ---- Multi-Cluster Global View (Clean 2-Row Layout) ----

function MultiClusterOverview({
  summary,
  clusters,
  error,
  onRetry,
  canWriteClusters,
  tasks,
  tasksLoading,
  onEnterCluster,
}: {
  summary: ClusterOverviewSummary;
  clusters: Cluster[];
  error?: Error;
  onRetry: () => void;
  canWriteClusters: boolean;
  tasks: AsyncTask[];
  tasksLoading: boolean;
  onEnterCluster: (clusterId: string) => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  return (
    <div className="space-y-5">
      <ClusterKpiGrid summary={summary} />

      <div className="grid gap-5 @4xl:grid-cols-12">
        <Card className="@4xl:col-span-8">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3.5">
            <CardTitle className="text-base">{t('overview.clusterInventory')}</CardTitle>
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
                actionLabel={canWriteClusters ? t('overview.importCluster') : undefined}
                onAction={canWriteClusters ? () => navigate(ROUTE_PATHS.CLUSTERS) : undefined}
              />
            ) : (
              <div className="divide-y">
                {clusters.map((cluster) => {
                  const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
                  const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
                  const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);
                  return (
                    <div key={cluster.id} className="flex flex-col gap-3 px-5 py-3.5 transition-colors hover:bg-muted/25 sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Link to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`} className="truncate text-sm font-semibold text-primary hover:text-primary/80 hover:underline">
                            {cluster.name}
                          </Link>
                          <ClusterEnvBadge environment={cluster.environment} />
                          <StatusBadge status={effectiveStatus} dot label={t(`clusters.status.${effectiveStatus}`)} />
                        </div>
                        <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                          <span className="font-mono">{cluster.code}</span>
                          {cluster.kubernetes_version && <><span>·</span><span className="font-mono">{cluster.kubernetes_version}</span></>}
                          <span>·</span>
                          <span className="tabular-nums">{t('clusters.columns.nodes')}: {cluster.node_ready_count}/{cluster.node_count}</span>
                          <span>·</span>
                          <span className="tabular-nums">Pods: {cluster.pod_count}</span>
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-4">
                        {[
                          { label: 'CPU', pct: cpuPct },
                          { label: 'MEM', pct: memPct },
                        ].map(({ label, pct }) => (
                          <div key={label} className="hidden w-24 space-y-1 md:block">
                            <div className="flex justify-between text-[11px] text-muted-foreground tabular-nums"><span>{label}</span><span>{pct}%</span></div>
                            <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5" />
                          </div>
                        ))}
                        {cluster.enabled && (
                          <Button type="button" variant="outline" size="sm" className="h-8 text-xs" onClick={() => onEnterCluster(cluster.id)}>
                            {t('overview.enterClusterView')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
                          </Button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="@4xl:col-span-4">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3.5">
            <CardTitle className="text-base">{t('overview.recentTasks')}</CardTitle>
            <Button variant="ghost" size="sm" asChild className="h-7 px-2 text-xs">
              <Link to={ROUTE_PATHS.TASKS}>
                {t('overview.viewTaskCenter')}<ArrowRight className="ml-1 h-3.5 w-3.5" />
              </Link>
            </Button>
          </CardHeader>
          <CardContent className="p-0">
            {tasksLoading && tasks.length === 0 ? (
              <div className="py-8 text-center text-xs text-muted-foreground">{t('rbac.loading')}</div>
            ) : tasks.length === 0 ? (
              <div className="px-4 py-8 text-center text-xs text-muted-foreground">{t('overview.noRecentTasks')}</div>
            ) : (
              <div className="divide-y">
                {tasks.map((task) => (
                  <Link key={task.id} to={ROUTE_PATHS.TASKS} className="block space-y-1.5 px-4 py-3 text-xs transition-colors hover:bg-muted/25">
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
      </div>
    </div>
  );
}

export default function Overview() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const persistedClusterId = useStore((s) => s.activeClusterId);
  const setActiveClusterContext = useStore((s) => s.setActiveClusterContext);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const hasGlobalScopeBar = useHasGlobalScopeBar();

  const canReadClusters = can(identity, 'clusters.read');
  const canWriteClusters = can(identity, 'clusters.write');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canWriteWorkloads = can(identity, 'workloads.write');
  const canUseAI = can(identity, 'ai.use');

  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [scope, setScope] = useState<string>('');
  const [allScopeAtClusterId, setAllScopeAtClusterId] = useState<string | null>(null);
  const [refreshTick, setRefreshTick] = useState(0);
  const [telemetry, setTelemetry] = useState<SingleClusterTelemetry | null>(null);
  const [telemetryLoading, setTelemetryLoading] = useState(false);
  const [namespaces, setNamespaces] = useState<string[]>([]);
  const [tasks, setTasks] = useState<AsyncTask[]>([]);
  const [tasksLoading, setTasksLoading] = useState(false);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string; tab: PodDetailTab } | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);

  const clustersResult = useRemote<ClusterListResult>(canReadClusters ? '/clusters' : null, { page: 1, page_size: 20 });
  const clusters = useMemo(() => clustersResult.data?.items ?? [], [clustersResult.data]);
  const enabledClusters = useMemo(() => clusters.filter((c) => c.enabled), [clusters]);

  const persistedScopeKey = persistedClusterId || '__none__';
  const defaultSingleCluster = useMemo(
    () => (persistedClusterId && enabledClusters.some((c) => c.id === persistedClusterId)
      ? enabledClusters.find((c) => c.id === persistedClusterId) ?? null
      : enabledClusters.find((c) => c.status === 'ready') ?? enabledClusters[0] ?? null),
    [persistedClusterId, enabledClusters],
  );

  const effectiveScope = useMemo(() => {
    if (hasGlobalScopeBar) {
      if (allScopeAtClusterId !== null && allScopeAtClusterId === persistedScopeKey) {
        return ALL_CLUSTERS_SCOPE;
      }
      return defaultSingleCluster ? defaultSingleCluster.id : ALL_CLUSTERS_SCOPE;
    }
    if (scope === ALL_CLUSTERS_SCOPE) return ALL_CLUSTERS_SCOPE;
    if (scope && enabledClusters.some((c) => c.id === scope)) return scope;
    return defaultSingleCluster ? defaultSingleCluster.id : ALL_CLUSTERS_SCOPE;
  }, [hasGlobalScopeBar, allScopeAtClusterId, persistedScopeKey, defaultSingleCluster, scope, enabledClusters]);

  const activeCluster = useMemo(
    () => (effectiveScope === ALL_CLUSTERS_SCOPE ? null : enabledClusters.find((c) => c.id === effectiveScope) ?? null),
    [effectiveScope, enabledClusters],
  );
  const activeClusterId = activeCluster?.id ?? '';

  const handleScopeChange = useCallback((next: string) => {
    setScope(next);
    if (next !== ALL_CLUSTERS_SCOPE) setActiveClusterContext(next);
  }, [setActiveClusterContext]);

  useEffect(() => {
    if (!canReadClusters || effectiveScope !== ALL_CLUSTERS_SCOPE) return;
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
  }, [canReadClusters, effectiveScope, refreshTick]);

  useEffect(() => {
    if (!canReadClusters || !activeClusterId) {
      queueMicrotask(() => { setTelemetry(null); setNamespaces([]); });
      return;
    }
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setTelemetryLoading(true);
      try {
        const [depRes, podRes, evRes, nsRes] = await Promise.all([
          canReadWorkloads
            ? k8sResourcesApi.listWorkloads(activeClusterId, ALL_NAMESPACES, 'deployments', { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          canReadWorkloads
            ? k8sResourcesApi.listPods(activeClusterId, ALL_NAMESPACES, { page: 1, page_size: 200 }).catch(() => null)
            : Promise.resolve(null),
          clustersApi.listClusterEvents(activeClusterId, { type: 'Warning', page: 1, page_size: 8 }).catch(() => null),
          canWriteWorkloads
            ? namespacesApi.list(activeClusterId, { page: 1, page_size: 100 }).catch(() => null)
            : Promise.resolve(null),
        ]);

        if (!active) return;
        setTelemetry({
          deployments: depRes ? summarizeWorkloads(depRes.items ?? [], depRes.total) : undefined,
          pods: podRes ? summarizePods(podRes.items ?? [], podRes.total) : undefined,
          attentionPods: podRes ? pickAttentionPods(podRes.items ?? []) : [],
          warningEvents: evRes?.items ?? [],
          warningEventTotal: evRes?.total ?? evRes?.items?.length ?? 0,
        });
        setNamespaces((nsRes?.items ?? []).map((n) => n.name));
      } finally {
        if (active) setTelemetryLoading(false);
      }
    });
    return () => { active = false; };
  }, [canReadClusters, canReadWorkloads, canWriteWorkloads, activeClusterId, refreshTick]);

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
            {enabledClusters.length > 0 && (
              hasGlobalScopeBar ? (
                <div className="inline-flex h-8 items-center rounded-lg border border-border/80 bg-muted/40 p-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => setAllScopeAtClusterId(persistedScopeKey)}
                    className={`h-7 rounded-md px-2.5 font-medium transition-colors ${
                      effectiveScope === ALL_CLUSTERS_SCOPE
                        ? 'bg-card text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('topNav.allClusters')} ({clusters.length})
                  </button>
                  <button
                    type="button"
                    onClick={() => setAllScopeAtClusterId(null)}
                    className={`h-7 rounded-md px-2.5 font-medium transition-colors ${
                      effectiveScope !== ALL_CLUSTERS_SCOPE
                        ? 'bg-card text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {defaultSingleCluster?.code ?? enabledClusters[0]?.code}
                  </button>
                </div>
              ) : (
                <Select value={effectiveScope} onValueChange={handleScopeChange}>
                  <SelectTrigger className="h-9 w-52 bg-background text-xs font-medium">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_CLUSTERS_SCOPE} className="text-xs font-medium">
                      {t('overview.allClusters', { count: clusters.length })}
                    </SelectItem>
                    {enabledClusters.map((c) => (
                      <SelectItem key={c.id} value={c.id} className="text-xs">
                        {c.name} ({c.code})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )
            )}
            <Button variant="outline" size="sm" onClick={handleRefreshAll} disabled={clustersResult.loading || telemetryLoading}>
              <RefreshCw className={`mr-1.5 h-4 w-4 ${clustersResult.loading || telemetryLoading ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
            {activeCluster ? (
              <>
                {canUseAI && (
                  <Button
                    variant="outline"
                    size="sm"
                    title={t('ai.oneClickDiagnoseTooltip')}
                    className="border-indigo-500/40 bg-indigo-500/8 text-indigo-700 hover:bg-indigo-500/15 hover:text-indigo-800 dark:border-indigo-400/40 dark:bg-indigo-500/12 dark:text-indigo-300 dark:hover:bg-indigo-500/22"
                    onClick={() => launchAiPrompt(buildClusterDiagnoseLaunch({ clusterId: activeCluster.id, clusterName: activeCluster.name, lang: i18n.language }))}
                  >
                    <Sparkles className="mr-1.5 h-4 w-4" />{t('ai.oneClickDiagnose')}
                  </Button>
                )}
                {canWriteWorkloads && (
                  <Button size="sm" onClick={() => setWizardOpen(true)}>
                    <Plus className="mr-1.5 h-4 w-4" />{t('overview.deployApp')}
                  </Button>
                )}
              </>
            ) : (
              <Button size="sm" asChild>
                <Link to={ROUTE_PATHS.CLUSTERS}>
                  <Server className="mr-1.5 h-4 w-4" />{t('clusters.nav')}
                </Link>
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      {canReadClusters ? (
        activeCluster ? (
          <>
            <SingleClusterOverview
              cluster={activeCluster}
              telemetry={telemetry}
              loading={telemetryLoading}
              canReadWorkloads={canReadWorkloads}
              canWriteWorkloads={canWriteWorkloads}
              canUseAI={canUseAI}
              onOpenWizard={() => setWizardOpen(true)}
              onOpenApplyYaml={() => setApplyOpen(true)}
              onInspectPod={setInspectPod}
              onDiagnosePod={(p) => launchAiPrompt(buildPodDiagnoseLaunch({ clusterId: activeClusterId, namespace: p.namespace, podName: p.name, lang: i18n.language }))}
            />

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

            <ResourceCreateWizardDialog
              open={wizardOpen}
              clusterId={activeClusterId}
              namespaces={namespaces}
              initialKind="Deployment"
              onOpenChange={setWizardOpen}
              onCreated={handleRefreshAll}
            />
          </>
        ) : (
          <MultiClusterOverview
            summary={clustersResult.data?.summary ?? EMPTY_SUMMARY}
            clusters={clusters}
            error={clustersResult.error}
            onRetry={clustersResult.reload}
            canWriteClusters={canWriteClusters}
            tasks={tasks}
            tasksLoading={tasksLoading}
            onEnterCluster={handleScopeChange}
          />
        )
      ) : (
        <RbacFallbackOverview />
      )}
    </div>
  );
}
