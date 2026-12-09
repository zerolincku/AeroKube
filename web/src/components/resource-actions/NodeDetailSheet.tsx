import { useCallback, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Ban, Check, CheckCircle2, Copy, ExternalLink, LogOut, RefreshCw, SquareTerminal, Tags } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode, type ClusterNodeDetail, type NodeCondition } from '@/api/modules/clusters';
import { k8sResourcesApi, type K8sEventItem, type NodeUsageMetric, type PodItem } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { cn } from '@/lib/utils';
import { NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { EventsListPanel, PodDetailSheet } from './PodDetailSheet';
import { LineNumberedYamlEditor } from './YamlEditorWithDiff';

export interface NodeDetailSheetProps {
  open: boolean;
  clusterId: string;
  nodeName: string | null;
  liveMetric?: NodeUsageMetric;
  refreshTick?: number;
  onOpenChange: (open: boolean) => void;
  onOpenPodsPage?: (nodeName: string) => void;
  onToggleCordon?: (node: ClusterNode) => Promise<void> | void;
  onEditMeta?: (node: ClusterNode) => void;
  onOpenSsh?: (node: ClusterNode) => void;
  onDrain?: (node: ClusterNode) => void;
}

function NodeStatusBadges({ detail }: { detail: ClusterNodeDetail }) {
  const { t } = useTranslation();
  const isReady = detail.status === 'Ready';
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {detail.unschedulable && (
        <StatusBadge status="warning" dot label={t('nodes.detail.statusUnschedulable')} />
      )}
      <StatusBadge
        status={isReady ? 'running' : 'notready'}
        dot
        label={isReady ? t('nodes.detail.statusRunning') : t('nodes.detail.statusNotReady')}
      />
    </div>
  );
}

function LabelsSection({ title, map }: { title: string; map: Record<string, string> }) {
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));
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
              className="inline-flex max-w-full items-center break-all rounded-md bg-secondary px-2 py-0.5 font-mono text-[11px] leading-snug text-secondary-foreground"
            >
              {k}={v}
            </span>
          ))
        )}
      </div>
    </div>
  );
}

function tryFormatJson(raw: string): string {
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

function AnnotationsSection({ title, map }: { title: string; map: Record<string, string> }) {
  const { t } = useTranslation();
  const [expandedKeys, setExpandedKeys] = useState<Record<string, boolean>>({});
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));

  const toggleExpand = (key: string) => {
    setExpandedKeys((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const handleCopy = async (key: string, value: string) => {
    await navigator.clipboard.writeText(value);
    setCopiedKey(key);
    toast.success(t('nodes.detail.valueCopied'));
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1500);
  };

  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      {entries.length === 0 ? (
        <span className="text-xs text-muted-foreground">—</span>
      ) : (
        <div className="divide-y rounded-lg border">
          {entries.map(([k, v]) => {
            const isLong = v.length > 140 || v.includes('\n');
            const expanded = Boolean(expandedKeys[k]);
            const displayValue = expanded ? tryFormatJson(v) : v;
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

function isConditionHealthy(cond: NodeCondition): boolean {
  if (cond.type === 'Ready') return cond.status === 'True';
  return cond.status === 'False';
}

function formatRoleLabel(role: string, t: (key: string) => string): string {
  const lower = role.toLowerCase();
  if (lower === 'control-plane' || lower === 'master') {
    return `${t('nodes.detail.roleControlPlane')} (${role})`;
  }
  if (lower === 'worker') {
    return `${t('nodes.detail.roleWorker')} (${role})`;
  }
  return role;
}

function NodeDetailBody({
  clusterId,
  nodeName,
  liveMetric,
  refreshTick = 0,
  onOpenPodsPage,
  onToggleCordon,
  onEditMeta,
  onOpenSsh,
  onDrain,
}: Omit<NodeDetailSheetProps, 'open' | 'onOpenChange'> & { nodeName: string }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'clusters.write');
  const canSSH = can(identity, 'nodes.ssh');
  const canReadWorkloads = can(identity, 'workloads.read');

  const [copiedYaml, setCopiedYaml] = useState(false);
  const [togglingCordon, setTogglingCordon] = useState(false);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string } | null>(null);

  const fetcher = useCallback(async () => {
    const [detail, podsRes, eventsRes, metricsRes] = await Promise.all([
      clustersApi.getNode(clusterId, nodeName),
      canReadWorkloads
        ? k8sResourcesApi.listPods(clusterId, ALL_NAMESPACES, { node: nodeName, page: 1, page_size: 100 }).catch(() => ({ items: [] as PodItem[] }))
        : Promise.resolve({ items: [] as PodItem[] }),
      canReadWorkloads
        ? k8sResourcesApi.listEvents(clusterId, ALL_NAMESPACES, { involved_kind: 'Node', involved_name: nodeName, page: 1, page_size: 100 }).catch(() => ({ items: [] as K8sEventItem[] }))
        : Promise.resolve({ items: [] as K8sEventItem[] }),
      liveMetric !== undefined
        ? Promise.resolve(null)
        : k8sResourcesApi.getNodeMetrics(clusterId).catch(() => null),
    ]);
    const resolvedMetric = liveMetric ?? (metricsRes?.available ? metricsRes.items[nodeName] : undefined);
    return { detail, pods: podsRes.items, events: eventsRes.items, metric: resolvedMetric };
  }, [clusterId, nodeName, canReadWorkloads, liveMetric]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `node-detail:${clusterId}:${nodeName}:${refreshTick}`,
  });

  const detail = data?.detail ?? null;
  const pods = data?.pods ?? [];
  const events = data?.events ?? [];
  const metric = liveMetric ?? data?.metric;

  const hasActions = Boolean(
    detail && (
      (canWrite && (onToggleCordon || onEditMeta || onDrain || (canSSH && onOpenSsh)))
    ),
  );

  const basicItems: Array<{ key: string; label: ReactNode; value: ReactNode; mono?: boolean; span?: string }> = detail
    ? [
        {
          key: 'status',
          label: <LabelWithTooltip label={t('nodes.detail.status')} tooltip={t('nodes.detail.statusHelp')} />,
          value: <NodeStatusBadges detail={detail} />,
        },
        {
          key: 'ip',
          label: t('nodes.detail.ipAddress'),
          value: detail.internal_ip || '—',
          mono: true,
        },
        ...(detail.external_ip
          ? [{ key: 'external_ip', label: t('nodes.detail.externalIp'), value: detail.external_ip, mono: true }]
          : []),
        {
          key: 'role',
          label: t('nodes.detail.role'),
          value: (
            <div className="flex flex-wrap gap-1">
              {(detail.roles.length > 0 ? detail.roles : ['worker']).map((role) => (
                <Badge key={role} variant="secondary" className="text-[11px] font-normal">
                  {formatRoleLabel(role, t)}
                </Badge>
              ))}
            </div>
          ),
        },
        {
          key: 'os_image',
          label: t('nodes.detail.osImage'),
          value: detail.os_image || '—',
        },
        {
          key: 'operating_system',
          label: t('nodes.detail.operatingSystem'),
          value: detail.operating_system || '—',
          mono: true,
        },
        {
          key: 'kernel_version',
          label: t('nodes.detail.kernelVersion'),
          value: detail.kernel_version || '—',
          mono: true,
        },
        {
          key: 'container_runtime',
          label: t('nodes.detail.containerRuntime'),
          value: detail.container_runtime || '—',
          mono: true,
        },
        {
          key: 'kubelet_version',
          label: t('nodes.detail.kubeletVersion'),
          value: detail.kubelet_version || '—',
          mono: true,
        },
        {
          key: 'kube_proxy_version',
          label: t('nodes.detail.kubeProxyVersion'),
          value: detail.kube_proxy_version || '—',
          mono: true,
        },
        {
          key: 'architecture',
          label: t('nodes.detail.architecture'),
          value: detail.architecture || '—',
          mono: true,
        },
        {
          key: 'created_at',
          label: t('nodes.detail.createdAt'),
          value: formatDateTime(detail.created_at),
          mono: true,
        },
        ...(detail.pod_cidrs?.length || detail.pod_cidr
          ? [{
              key: 'pod_cidr',
              label: t('nodes.detail.podCidr'),
              value: detail.pod_cidrs?.length ? detail.pod_cidrs.join(', ') : detail.pod_cidr,
              mono: true,
            }]
          : []),
        ...(detail.hostname && detail.hostname !== detail.name
          ? [{ key: 'hostname', label: t('nodes.detail.hostname'), value: detail.hostname, mono: true }]
          : []),
        ...(detail.provider_id
          ? [{ key: 'provider_id', label: t('nodes.detail.providerId'), value: detail.provider_id, mono: true, span: 'sm:col-span-2' }]
          : []),
      ]
    : [];

  const podPct = detail ? calcUsagePercent(detail.pod_count, detail.pod_capacity) : 0;

  return (
    <>
      <SheetHeader className="space-y-2.5 pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{t('nodes.detail.title', { name: nodeName })}</span>
            {detail && <NodeStatusBadges detail={detail} />}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={() => void refetch()}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        <SheetDescription className="sr-only">{t('nodes.detail.title', { name: nodeName })}</SheetDescription>
        {hasActions && detail && (
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
            {canWrite && onToggleCordon && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                disabled={togglingCordon}
                onClick={async () => {
                  setTogglingCordon(true);
                  try {
                    await onToggleCordon(detail);
                    await refetch();
                  } finally {
                    setTogglingCordon(false);
                  }
                }}
              >
                {detail.unschedulable ? <CheckCircle2 className="mr-1.5 h-3.5 w-3.5" /> : <Ban className="mr-1.5 h-3.5 w-3.5" />}
                {detail.unschedulable ? t('nodes.actions.uncordon') : t('nodes.actions.cordon')}
              </Button>
            )}
            {canWrite && onEditMeta && (
              <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => onEditMeta(detail)}>
                <Tags className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.editMeta')}
              </Button>
            )}
            {canWrite && canSSH && onOpenSsh && (
              <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => onOpenSsh(detail)}>
                <SquareTerminal className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.ssh')}
              </Button>
            )}
            {canWrite && onDrain && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 border-amber-500/40 text-xs text-amber-600 hover:text-amber-600 dark:text-amber-400"
                onClick={() => onDrain(detail)}
              >
                <LogOut className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.drain')}
              </Button>
            )}
          </div>
        )}
      </SheetHeader>

      {loading && !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : error || !detail ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">
          {error?.message || t('common.error')}
        </div>
      ) : (
        <Tabs defaultValue="info" className="mt-4 space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('nodes.detail.tabInfo')}</TabsTrigger>
            {canReadWorkloads && (
              <TabsTrigger value="pods">
                {t('nodes.detail.tabPods')} ({pods.length})
              </TabsTrigger>
            )}
            {canReadWorkloads && (
              <TabsTrigger value="events">
                {t('nodes.detail.tabEvents')} ({events.length})
              </TabsTrigger>
            )}
            <TabsTrigger value="yaml">{t('nodes.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('nodes.detail.basicInfoTitle')}</h3>
              <dl className="grid gap-3.5 rounded-lg border p-4 text-sm sm:grid-cols-2">
                {basicItems.map((item) => (
                  <div key={item.key} className={item.span}>
                    <dt className="text-xs text-muted-foreground">{item.label}</dt>
                    <dd className={`mt-1 break-all ${item.mono ? 'font-mono text-xs font-medium' : 'text-xs font-medium'}`}>
                      {item.value}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>

            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('nodes.detail.resourcesTitle')}</h3>
              <div className="grid gap-4 rounded-lg border p-4 sm:grid-cols-2">
                <div className="space-y-2">
                  <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.cpu')}</div>
                  <NodeResourceUsageBar
                    kind="cpu"
                    liveValue={metric?.cpu_milli}
                    requestedValue={detail.cpu_requested_milli}
                    allocatableValue={detail.cpu_allocatable_milli}
                    capacityValue={detail.cpu_capacity_milli}
                  />
                  <div className="space-y-0.5 font-mono text-[11px] text-muted-foreground">
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.requestsLimits')}</span>
                      <span>{formatCPUMilli(detail.cpu_requested_milli)} / {formatCPUMilli(detail.cpu_limit_milli)}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.allocatableCapacity')}</span>
                      <span>{formatCPUMilli(detail.cpu_allocatable_milli)} / {formatCPUMilli(detail.cpu_capacity_milli)}</span>
                    </div>
                  </div>
                </div>

                <div className="space-y-2">
                  <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.memory')}</div>
                  <NodeResourceUsageBar
                    kind="memory"
                    liveValue={metric?.memory_bytes}
                    requestedValue={detail.memory_requested_bytes}
                    allocatableValue={detail.memory_allocatable_bytes}
                    capacityValue={detail.memory_capacity_bytes}
                  />
                  <div className="space-y-0.5 font-mono text-[11px] text-muted-foreground">
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.requestsLimits')}</span>
                      <span>{formatBytes(detail.memory_requested_bytes)} / {formatBytes(detail.memory_limit_bytes)}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.allocatableCapacity')}</span>
                      <span>{formatBytes(detail.memory_allocatable_bytes)} / {formatBytes(detail.memory_capacity_bytes)}</span>
                    </div>
                  </div>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-baseline justify-between gap-2 text-xs">
                    <span className="font-medium text-muted-foreground">{t('nodes.detail.pods')}</span>
                    <span className="font-mono">{detail.pod_count} / {detail.pod_capacity} ({podPct}%)</span>
                  </div>
                  <Progress value={podPct} variant={progressVariantForPercent(podPct)} className="h-1.5" />
                </div>

                {detail.ephemeral_storage_capacity_bytes > 0 && (
                  <div className="space-y-1">
                    <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.ephemeralStorage')}</div>
                    <div className="font-mono text-xs">
                      {formatBytes(detail.ephemeral_storage_allocatable_bytes)}
                      <span className="text-muted-foreground"> / {formatBytes(detail.ephemeral_storage_capacity_bytes)}</span>
                    </div>
                  </div>
                )}
              </div>
            </div>

            {detail.conditions.length > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-semibold">{t('nodes.detail.conditionsTitle')}</h3>
                <div className="divide-y rounded-lg border text-xs">
                  {detail.conditions.map((cond) => {
                    const healthy = isConditionHealthy(cond);
                    return (
                      <div key={cond.type} className="space-y-1 px-3.5 py-2.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-mono font-medium text-foreground">{cond.type}</span>
                            <StatusBadge status={healthy ? 'ready' : 'error'} dot label={cond.status} />
                            {cond.reason && <span className="font-mono text-[11px] text-muted-foreground">{cond.reason}</span>}
                          </div>
                          {cond.last_transition_time && (
                            <span className="font-mono text-[11px] text-muted-foreground">{formatDateTime(cond.last_transition_time)}</span>
                          )}
                        </div>
                        {cond.message && <p className="text-[11px] leading-relaxed text-muted-foreground">{cond.message}</p>}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="space-y-2">
              <h3 className="text-xs font-semibold text-muted-foreground">{t('nodes.detail.taintsTitle')}</h3>
              {(detail.taints ?? []).length === 0 ? (
                <span className="text-xs text-muted-foreground">{t('nodes.detail.noTaints')}</span>
              ) : (
                <div className="flex flex-wrap gap-1.5">
                  {(detail.taints ?? []).map((ta, idx) => (
                    <span
                      key={`${ta.key}-${ta.effect}-${idx}`}
                      className="inline-flex max-w-full items-center break-all rounded-md border px-2 py-0.5 font-mono text-[11px] leading-snug text-foreground"
                    >
                      {ta.key}{ta.value ? `=${ta.value}` : ''}:{ta.effect}
                    </span>
                  ))}
                </div>
              )}
            </div>

            <LabelsSection title={t('nodes.detail.labelsTitle')} map={detail.labels ?? {}} />
            <AnnotationsSection title={t('nodes.detail.annotationsTitle')} map={detail.annotations ?? {}} />
          </TabsContent>

          {canReadWorkloads && (
            <TabsContent value="pods" className="space-y-3">
              {onOpenPodsPage && (
                <div className="flex justify-end">
                  <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => onOpenPodsPage(nodeName)}>
                    <ExternalLink className="mr-1.5 h-3.5 w-3.5" />
                    {t('nodes.detail.openPodList')}
                  </Button>
                </div>
              )}
              {pods.length === 0 ? (
                <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('nodes.detail.emptyPods')}</div>
              ) : (
                <div className="divide-y rounded-lg border text-xs">
                  {pods.map((pod) => {
                    const statusKey = (pod.status || 'unknown').toLowerCase();
                    return (
                      <div key={`${pod.namespace}/${pod.name}`} className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5">
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              className="truncate text-left font-mono font-medium text-foreground hover:text-primary hover:underline"
                              onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace })}
                            >
                              {pod.name}
                            </button>
                            <Badge variant="secondary" className="font-mono text-[10px] font-normal">{pod.namespace}</Badge>
                            <StatusBadge status={statusKey} dot label={t(`pods.status.${statusKey}`, { defaultValue: pod.status })} />
                          </div>
                          <div className="flex flex-wrap items-center gap-3 font-mono text-[11px] text-muted-foreground">
                            <span>IP: {pod.pod_ip || '—'}</span>
                            <span>{t('pods.columns.ready')}: {pod.ready_containers}/{pod.total_containers}</span>
                            <span>{t('pods.columns.restarts')}: {pod.restarts}</span>
                          </div>
                        </div>
                        <span className="font-mono text-[11px] text-muted-foreground">{formatDateTime(pod.created_at)}</span>
                      </div>
                    );
                  })}
                </div>
              )}
            </TabsContent>
          )}

          {canReadWorkloads && (
            <TabsContent value="events" className="space-y-3">
              <EventsListPanel events={events} loading={loading && !data} />
            </TabsContent>
          )}

          <TabsContent value="yaml" className="space-y-3">
            <div className="flex justify-end">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                onClick={async () => {
                  await navigator.clipboard.writeText(detail.yaml);
                  setCopiedYaml(true);
                  toast.success(t('nodes.detail.copied'));
                  window.setTimeout(() => setCopiedYaml(false), 1500);
                }}
              >
                {copiedYaml ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
                {t('nodes.detail.copyYaml')}
              </Button>
            </div>
            <LineNumberedYamlEditor value={detail.yaml} readOnly fillViewport />
          </TabsContent>
        </Tabs>
      )}

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={clusterId}
        namespace={inspectPod?.namespace ?? ''}
        podName={inspectPod?.name ?? ''}
        onOpenChange={(o) => { if (!o) setInspectPod(null); }}
      />
    </>
  );
}

export function NodeDetailSheet(props: NodeDetailSheetProps) {
  const { open, clusterId, nodeName, onOpenChange } = props;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-[min(48rem,calc(100vw-2rem))]">
        {open && clusterId && nodeName && (
          <NodeDetailBody key={`${clusterId}:${nodeName}`} {...props} nodeName={nodeName} />
        )}
      </SheetContent>
    </Sheet>
  );
}
