import { useCallback, useEffect, useState } from 'react';
import { Link, useInRouterContext } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle, Box, ExternalLink, Layers, Network, RefreshCw, Shield, Sparkles, HardDriveDownload,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  namespacesApi, type ClusterNamespaceDetail, type NamespacePSAInput, type NamespaceResourceSummary,
} from '@/api/modules/namespaces';
import { k8sResourcesApi, type K8sEventItem } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useCloseOnAiOpen } from '@/hooks/use-close-on-ai-open';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { buildNamespaceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { ErrorNotice } from '@/components/rbac/shared';
import { EventsListPanel, K8sAnnotationsSection, K8sLabelsSection, QuickActionButton } from '@/components/k8s/K8sPrimitives';
import { ExtendedResourceSlotBar } from '@/components/clusters/ExtendedResourceWidgets';
import { buildExtendedAllocations } from '@/lib/extended-resources';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';

const PSA_LEVELS = ['', 'privileged', 'baseline', 'restricted'] as const;

function formatQuantityMap(m?: Record<string, string>): string {
  if (!m) return '—';
  const entries = Object.entries(m);
  if (entries.length === 0) return '—';
  return entries.map(([k, v]) => `${k}: ${v}`).join(', ');
}

function NamespaceDetailBody({
  clusterId,
  namespaceName,
  onUpdated,
  onNavigate,
}: {
  clusterId: string;
  namespaceName: string;
  onUpdated?: () => void;
  onNavigate?: (path: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const resourceCatalog = useResourceCatalog();
  const inRouter = useInRouterContext();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'namespaces.write');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canReadResources = can(identity, 'resources.read');
  const canReadSecrets = can(identity, 'resources.secrets.read');
  const canUseAI = can(identity, 'ai.use');

  const [activeTab, setActiveTab] = useState('info');
  const [fetchedSummary, setFetchedSummary] = useState<NamespaceResourceSummary | null>(null);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);

  const [psaOpen, setPsaOpen] = useState(false);
  const [psaSaving, setPsaSaving] = useState(false);
  const [psaForm, setPsaForm] = useState<NamespacePSAInput>({
    enforce: '', enforce_version: '',
    audit: '', audit_version: '',
    warn: '', warn_version: '',
  });

  const fetcher = useCallback(() => namespacesApi.get(clusterId, namespaceName), [clusterId, namespaceName]);
  const { data: detail, loading, error, refetch } = useFetchData<ClusterNamespaceDetail>(fetcher, { requestKey: `${clusterId}:${namespaceName}` });

  const summaryData = detail?.resource_summary ?? fetchedSummary;

  useEffect(() => {
    if (!detail || detail.resource_summary) return;
    let active = true;
    namespacesApi.getSummary(clusterId, namespaceName)
      .then((res) => { if (active) setFetchedSummary(res); })
      .catch(() => {});
    return () => { active = false; };
  }, [detail, clusterId, namespaceName]);

  const loadEvents = useCallback(async () => {
    if (!canReadWorkloads) return;
    setEventsLoading(true);
    try {
      const res = await k8sResourcesApi.listEvents(clusterId, namespaceName, { page: 1, page_size: 100 });
      setEvents(res.items ?? []);
    } catch {
      setEvents([]);
    } finally {
      setEventsLoading(false);
    }
  }, [clusterId, namespaceName, canReadWorkloads]);

  useEffect(() => {
    if (activeTab !== 'events') return;
    let active = true;
    queueMicrotask(() => {
      if (active) void loadEvents();
    });
    return () => { active = false; };
  }, [activeTab, loadEvents]);

  const buildJumpTarget = (path: string) =>
    `${path}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(namespaceName)}`;

  const jumpTo = (path: string) => {
    const full = buildJumpTarget(path);
    if (onNavigate) onNavigate(full);
  };

  const limitRangeEntries = detail ? ([
    ['namespaces.form.defaultCpuReq', detail.managed_quota.default_cpu_request],
    ['namespaces.form.defaultCpuLim', detail.managed_quota.default_cpu_limit],
    ['namespaces.form.defaultMemReq', detail.managed_quota.default_memory_request],
    ['namespaces.form.defaultMemLim', detail.managed_quota.default_memory_limit],
  ] as const).filter(([, v]) => Boolean(v)) : [];

  const extendedQuotaItems = detail?.extended_quotas?.length
    ? buildExtendedAllocations(
        {
          allocatable: Object.fromEntries(detail.extended_quotas.map((q) => [q.resource, q.hard])),
          capacity: Object.fromEntries(detail.extended_quotas.map((q) => [q.resource, q.hard])),
          requested: Object.fromEntries(detail.extended_quotas.map((q) => [q.resource, q.used])),
        },
        resourceCatalog,
        i18n.language,
      )
    : [];

  const quotaBars = detail ? [
    detail.quota_usage.cpu_request_hard_milli > 0 && { label: 'CPU Request', text: `${formatCPUMilli(detail.quota_usage.cpu_request_used_milli)} / ${formatCPUMilli(detail.quota_usage.cpu_request_hard_milli)}`, pct: calcUsagePercent(detail.quota_usage.cpu_request_used_milli, detail.quota_usage.cpu_request_hard_milli) },
    detail.quota_usage.cpu_limit_hard_milli > 0 && { label: 'CPU Limit', text: `${formatCPUMilli(detail.quota_usage.cpu_limit_used_milli)} / ${formatCPUMilli(detail.quota_usage.cpu_limit_hard_milli)}`, pct: calcUsagePercent(detail.quota_usage.cpu_limit_used_milli, detail.quota_usage.cpu_limit_hard_milli) },
    detail.quota_usage.memory_request_hard_bytes > 0 && { label: 'Memory Request', text: `${formatBytes(detail.quota_usage.memory_request_used_bytes)} / ${formatBytes(detail.quota_usage.memory_request_hard_bytes)}`, pct: calcUsagePercent(detail.quota_usage.memory_request_used_bytes, detail.quota_usage.memory_request_hard_bytes) },
    detail.quota_usage.memory_limit_hard_bytes > 0 && { label: 'Memory Limit', text: `${formatBytes(detail.quota_usage.memory_limit_used_bytes)} / ${formatBytes(detail.quota_usage.memory_limit_hard_bytes)}`, pct: calcUsagePercent(detail.quota_usage.memory_limit_used_bytes, detail.quota_usage.memory_limit_hard_bytes) },
    detail.quota_usage.pods_hard > 0 && { label: 'Pods', text: `${detail.quota_usage.pods_used} / ${detail.quota_usage.pods_hard}`, pct: calcUsagePercent(detail.quota_usage.pods_used, detail.quota_usage.pods_hard) },
    (detail.storage_limit_bytes ?? 0) > 0 && {
      label: t('namespaces.detail.storageQuota', { defaultValue: 'Storage' }),
      text: `${formatBytes(detail.storage_used_bytes ?? 0)} / ${formatBytes(detail.storage_limit_bytes ?? 0)}`,
      pct: calcUsagePercent(detail.storage_used_bytes ?? 0, detail.storage_limit_bytes ?? 0),
    },
    extendedQuotaItems.length === 0 && (detail.gpu_limit ?? 0) > 0 && {
      label: 'GPU',
      text: `${detail.gpu_used ?? 0} / ${detail.gpu_limit}`,
      pct: calcUsagePercent(detail.gpu_used ?? 0, detail.gpu_limit ?? 0),
    },
  ].filter(Boolean) as Array<{ label: string; text: string; pct: number; span?: string }> : [];

  const hasQuotaConfigured = Boolean(
    detail && (
      detail.quota_usage.configured
      || quotaBars.length > 0
      || extendedQuotaItems.length > 0
      || (detail.object_counts?.length ?? 0) > 0
    ),
  );

  const summaryCards = summaryData ? [
    { key: 'deployments', label: 'Deployments', count: summaryData.deployments, path: ROUTE_PATHS.DEPLOYMENTS, allowed: canReadWorkloads },
    { key: 'statefulsets', label: 'StatefulSets', count: summaryData.statefulsets, path: ROUTE_PATHS.STATEFULSETS, allowed: canReadWorkloads },
    { key: 'daemonsets', label: 'DaemonSets', count: summaryData.daemonsets, path: ROUTE_PATHS.DAEMONSETS, allowed: canReadWorkloads },
    { key: 'jobs', label: 'Jobs', count: summaryData.jobs, path: ROUTE_PATHS.JOBS, allowed: canReadWorkloads },
    { key: 'cronjobs', label: 'CronJobs', count: summaryData.cronjobs, path: ROUTE_PATHS.CRONJOBS, allowed: canReadWorkloads },
    { key: 'pods', label: 'Pods', count: summaryData.pods, path: ROUTE_PATHS.PODS, allowed: canReadWorkloads },
    { key: 'services', label: 'Services', count: summaryData.services, path: ROUTE_PATHS.SERVICES, allowed: canReadResources },
    { key: 'pvcs', label: 'PVCs', count: summaryData.pvcs, path: ROUTE_PATHS.PVCS, allowed: canReadResources },
    { key: 'secrets', label: 'Secrets', count: summaryData.secrets, path: ROUTE_PATHS.SECRETS, allowed: canReadSecrets },
    { key: 'configmaps', label: 'ConfigMaps', count: summaryData.configmaps, path: ROUTE_PATHS.CONFIGMAPS, allowed: canReadResources },
  ] : [];

  const handleSavePSA = async () => {
    setPsaSaving(true);
    try {
      await namespacesApi.updatePSA(clusterId, namespaceName, {
        enforce: psaForm.enforce || '',
        enforce_version: psaForm.enforce ? (psaForm.enforce_version || '') : '',
        audit: psaForm.audit || '',
        audit_version: psaForm.audit ? (psaForm.audit_version || '') : '',
        warn: psaForm.warn || '',
        warn_version: psaForm.warn ? (psaForm.warn_version || '') : '',
      });
      toast.success(t('namespaces.toast.psaSaved', { defaultValue: 'Pod Security Admission updated' }));
      setPsaOpen(false);
      onUpdated?.();
      await refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setPsaSaving(false);
    }
  };

  return (
    <>
      <SheetHeader className="pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{t('namespaces.detail.title', { name: namespaceName })}</span>
            {detail && <StatusBadge status={detail.status.toLowerCase()} dot label={t(`namespaces.status.${detail.status.toLowerCase()}`, { defaultValue: detail.status })} />}
            {detail?.is_system && <Badge variant="secondary" className="font-sans text-xs">{t('namespaces.systemBadge')}</Badge>}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={() => void refetch()}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        <SheetDescription className="sr-only">{t('namespaces.detail.title', { name: namespaceName })}</SheetDescription>
        {detail && (
          <div className="flex flex-wrap items-center gap-1.5 pt-1">
            {canReadWorkloads && (
              <>
                <QuickActionButton tone="cyan" onClick={() => jumpTo(ROUTE_PATHS.DEPLOYMENTS)}>
                  <Layers className="mr-1 h-3.5 w-3.5" />{t('namespaces.actions.viewWorkloads')}
                </QuickActionButton>
                <QuickActionButton tone="sky" onClick={() => jumpTo(ROUTE_PATHS.PODS)}>
                  <Box className="mr-1 h-3.5 w-3.5" />{t('namespaces.actions.viewPods')}
                </QuickActionButton>
              </>
            )}
            {canReadResources && (
              <>
                <QuickActionButton tone="cyan" onClick={() => jumpTo(ROUTE_PATHS.SERVICES)}>
                  <Network className="mr-1 h-3.5 w-3.5" />Services
                </QuickActionButton>
                <QuickActionButton tone="violet" onClick={() => jumpTo(ROUTE_PATHS.PVCS)}>
                  <HardDriveDownload className="mr-1 h-3.5 w-3.5" />PVCs
                </QuickActionButton>
              </>
            )}
            {canUseAI && (
              <QuickActionButton tone="indigo" onClick={() => launchAiPrompt(buildNamespaceDiagnoseLaunch({ clusterId, namespace: namespaceName, lang: i18n.language }))}>
                <Sparkles className="mr-1 h-3.5 w-3.5" />{t('ai.aiDiagnose')}
              </QuickActionButton>
            )}
          </div>
        )}
      </SheetHeader>

      {error ? (
        <div className="mt-4">
          <ErrorNotice error={error} retry={() => void refetch()} />
        </div>
      ) : loading || !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : (
        <Tabs value={activeTab} onValueChange={setActiveTab} className="mt-4 space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('namespaces.detail.tabInfo')}</TabsTrigger>
            {canReadWorkloads && <TabsTrigger value="events">{t('nodes.detail.tabEvents')}</TabsTrigger>}
            <TabsTrigger value="yaml">{t('namespaces.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            {(detail.status === 'Terminating' || (detail.finalizers?.length ?? 0) > 0 || (detail.conditions?.length ?? 0) > 0) && (
              <Alert variant={detail.status === 'Terminating' ? 'destructive' : 'default'}>
                <AlertDescription className="space-y-2 text-xs">
                  <div className="flex items-center gap-1.5 font-semibold">
                    <AlertTriangle className="h-4 w-4 shrink-0" />
                    <span>
                      {detail.status === 'Terminating'
                        ? t('namespaces.detail.terminatingAlert', { defaultValue: 'Namespace is stuck in Terminating state — inspect Finalizers & Conditions below' })
                        : t('namespaces.detail.lifecycleTitle', { defaultValue: 'Finalizers & Conditions' })}
                    </span>
                  </div>
                  {(detail.finalizers?.length ?? 0) > 0 && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-muted-foreground">Finalizers:</span>
                      {detail.finalizers!.map((f) => (
                        <Badge key={f} variant="outline" className="font-mono text-[10px]">{f}</Badge>
                      ))}
                    </div>
                  )}
                  {(detail.conditions?.length ?? 0) > 0 && (
                    <div className="space-y-1">
                      {detail.conditions!.map((c, idx) => (
                        <div key={`${c.type}-${idx}`} className="rounded bg-background/60 px-2 py-1 font-mono text-[11px]">
                          <span className="font-semibold">{c.type}</span> ({c.status}) {c.reason ? `· ${c.reason}` : ''} {c.message ? `— ${c.message}` : ''}
                        </div>
                      ))}
                    </div>
                  )}
                </AlertDescription>
              </Alert>
            )}

            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.form.displayName')}</dt><dd className="mt-1 font-medium">{detail.display_name || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.detail.creator')}</dt><dd className="mt-1">{detail.creator || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.columns.createdAt')}</dt><dd className="mt-1">{formatDateTime(detail.created_at)}</dd></div>
              {detail.description && <div className="sm:col-span-2"><dt className="text-xs text-muted-foreground">{t('namespaces.form.description')}</dt><dd className="mt-1">{detail.description}</dd></div>}
            </dl>

            {summaryCards.length > 0 && (
              <div className="space-y-2.5 rounded-lg border p-4">
                <h3 className="text-sm font-semibold">{t('namespaces.detail.resourceOverview', { defaultValue: 'Resource Overview' })}</h3>
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
                  {summaryCards.map((item) => {
                    const inner = (
                      <>
                        <div className="flex w-full items-center justify-between text-[11px] text-muted-foreground">
                          <span className="truncate">{item.label}</span>
                          {item.allowed && <ExternalLink className="h-3 w-3 shrink-0 opacity-60" />}
                        </div>
                        <div className="mt-1 flex items-baseline gap-1.5">
                          <span className="font-mono text-base font-bold tabular-nums">{item.count.total}</span>
                          {(item.count.abnormal ?? 0) > 0 && (
                            <Badge variant="destructive" className="h-4 px-1 text-[10px]">
                              {item.count.abnormal} !
                            </Badge>
                          )}
                        </div>
                      </>
                    );
                    const cls = 'flex flex-col items-start rounded-md border bg-muted/20 p-2.5 text-left';
                    if (!item.allowed) {
                      return <div key={item.key} className={cls}>{inner}</div>;
                    }
                    if (!onNavigate && inRouter) {
                      return (
                        <Link
                          key={item.key}
                          to={buildJumpTarget(item.path)}
                          className={`${cls} transition-colors hover:border-primary/40 hover:bg-primary/5`}
                        >
                          {inner}
                        </Link>
                      );
                    }
                    return (
                      <button
                        key={item.key}
                        type="button"
                        onClick={() => jumpTo(item.path)}
                        className={`${cls} transition-colors hover:border-primary/40 hover:bg-primary/5`}
                      >
                        {inner}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="space-y-3 rounded-lg border p-4">
              <div className="flex items-center justify-between gap-2">
                <h3 className="flex items-center gap-1.5 text-sm font-semibold">
                  <Shield className="h-4 w-4 text-primary" />
                  <span>{t('namespaces.detail.psaSection', { defaultValue: 'Pod Security Admission (PSA)' })}</span>
                </h3>
                {canWrite && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 text-xs"
                    onClick={() => {
                      if (!psaOpen) {
                        const psa = detail.psa_labels ?? detail.labels ?? {};
                        setPsaForm({
                          enforce: psa['pod-security.kubernetes.io/enforce'] ?? '',
                          enforce_version: psa['pod-security.kubernetes.io/enforce-version'] ?? '',
                          audit: psa['pod-security.kubernetes.io/audit'] ?? '',
                          audit_version: psa['pod-security.kubernetes.io/audit-version'] ?? '',
                          warn: psa['pod-security.kubernetes.io/warn'] ?? '',
                          warn_version: psa['pod-security.kubernetes.io/warn-version'] ?? '',
                        });
                      }
                      setPsaOpen((v) => !v);
                    }}
                  >
                    {psaOpen ? t('common.actions.cancel') : t('namespaces.detail.configurePsa', { defaultValue: 'Configure PSA' })}
                  </Button>
                )}
              </div>
              {!psaOpen ? (
                <div className="grid gap-2 text-xs sm:grid-cols-3">
                  {(['enforce', 'audit', 'warn'] as const).map((mode) => {
                    const level = (detail.psa_labels ?? detail.labels)?.[`pod-security.kubernetes.io/${mode}`];
                    const ver = (detail.psa_labels ?? detail.labels)?.[`pod-security.kubernetes.io/${mode}-version`];
                    return (
                      <div key={mode} className="rounded border bg-muted/20 px-2.5 py-2">
                        <div className="text-[11px] uppercase text-muted-foreground">{mode}</div>
                        <div className="mt-1 font-mono font-medium">
                          {level ? `${level}${ver ? ` (${ver})` : ''}` : '—'}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="space-y-3 rounded-lg border bg-muted/20 p-3">
                  {(['enforce', 'audit', 'warn'] as const).map((mode) => (
                    <div key={mode} className="grid grid-cols-12 items-center gap-2">
                      <Label className="col-span-2 text-xs uppercase">{mode}</Label>
                      <div className="col-span-5">
                        <Select
                          value={psaForm[mode] || '_none'}
                          onValueChange={(v) => setPsaForm((prev) => ({ ...prev, [mode]: v === '_none' ? '' : v }))}
                        >
                          <SelectTrigger className="h-8 text-xs"><SelectValue /></SelectTrigger>
                          <SelectContent>
                            {PSA_LEVELS.map((lvl) => (
                              <SelectItem key={lvl || '_none'} value={lvl || '_none'}>
                                {lvl || t('namespaces.detail.psaUnset', { defaultValue: 'Unset' })}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <Input
                        value={psaForm[`${mode}_version`] ?? ''}
                        disabled={!psaForm[mode]}
                        onChange={(e) => setPsaForm((prev) => ({ ...prev, [`${mode}_version`]: e.target.value }))}
                        placeholder="latest / v1.32"
                        className="col-span-5 h-8 font-mono text-xs"
                      />
                    </div>
                  ))}
                  <div className="flex justify-end gap-2">
                    <Button type="button" size="sm" variant="outline" disabled={psaSaving} onClick={() => setPsaOpen(false)}>
                      {t('common.actions.cancel')}
                    </Button>
                    <Button type="button" size="sm" disabled={psaSaving} onClick={() => void handleSavePSA()}>
                      {t('common.actions.saveChanges')}
                    </Button>
                  </div>
                </div>
              )}
            </div>

            <div className="space-y-3 rounded-lg border p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold"><LabelWithTooltip label={t('namespaces.detail.quotaSection')} tooltip={t('namespaces.detail.quotaSectionHelp')} /></h3>
                {(detail.quota_scopes?.length ?? 0) > 0 && (
                  <div className="flex flex-wrap gap-1">
                    {detail.quota_scopes!.map((sc) => (
                      <Badge key={sc} variant="outline" className="font-mono text-[10px]">Scope: {sc}</Badge>
                    ))}
                  </div>
                )}
              </div>
              {!hasQuotaConfigured || (quotaBars.length === 0 && extendedQuotaItems.length === 0 && (detail.object_counts?.length ?? 0) === 0) ? (
                <p className="text-xs text-muted-foreground">{t('namespaces.unlimited')}</p>
              ) : (
                <div className="space-y-3">
                  {quotaBars.length > 0 && (
                    <div className="grid gap-4 sm:grid-cols-2">
                      {quotaBars.map((b) => (
                        <div key={b.label} className={`space-y-1 text-xs ${b.span ?? ''}`}>
                          <div className="flex justify-between"><span className="text-muted-foreground">{b.label}</span><span className="font-mono">{b.text}</span></div>
                          <Progress value={b.pct} variant={progressVariantForPercent(b.pct)} className="h-1.5" />
                        </div>
                      ))}
                    </div>
                  )}
                  {extendedQuotaItems.length > 0 && (
                    <div className="space-y-2 border-t pt-2.5">
                      <div className="text-xs font-medium text-muted-foreground">
                        {t('namespaces.detail.extendedQuotas', { defaultValue: 'Extended Resource Quotas (GPU / Network / Hugepages)' })}
                      </div>
                      <div className="grid gap-2 sm:grid-cols-2">
                        {extendedQuotaItems.map((item) => (
                          <ExtendedResourceSlotBar key={item.key} item={item} compact />
                        ))}
                      </div>
                    </div>
                  )}
                  {(detail.object_counts?.length ?? 0) > 0 && (
                    <div className="space-y-1.5 border-t pt-2.5">
                      <div className="text-xs font-medium text-muted-foreground">
                        {t('namespaces.detail.objectQuotas', { defaultValue: 'Object Count Quotas' })}
                      </div>
                      <div className="grid gap-2 sm:grid-cols-2">
                        {detail.object_counts!.map((oc) => {
                          const pct = calcUsagePercent(oc.used, oc.hard);
                          return (
                            <div key={oc.resource} className="space-y-1 text-xs">
                              <div className="flex justify-between font-mono">
                                <span className="truncate text-muted-foreground">{oc.resource}</span>
                                <span>{oc.used} / {oc.hard}</span>
                              </div>
                              <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5" />
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>

            {(limitRangeEntries.length > 0 || (detail.limit_ranges?.length ?? 0) > 0) && (
              <div className="space-y-3 rounded-lg border p-4">
                <h3 className="text-sm font-semibold"><LabelWithTooltip label={t('namespaces.detail.limitRangeSection')} tooltip={t('namespaces.detail.limitRangeSectionHelp')} /></h3>
                {limitRangeEntries.length > 0 && (
                  <dl className="grid gap-3 text-xs sm:grid-cols-2">
                    {limitRangeEntries.map(([k, v]) => (
                      <div key={k}><dt className="text-muted-foreground">{t(k)}</dt><dd className="mt-0.5 font-mono font-medium">{v}</dd></div>
                    ))}
                  </dl>
                )}
                {(detail.limit_ranges?.length ?? 0) > 0 && (
                  <div className="space-y-2 border-t pt-2.5">
                    {detail.limit_ranges!.map((lr, idx) => (
                      <div key={`${lr.limit_range_name}-${lr.type}-${idx}`} className="space-y-1 rounded border bg-muted/20 p-2.5 text-xs">
                        <div className="flex items-center justify-between font-mono font-medium">
                          <span>{lr.limit_range_name}</span>
                          <Badge variant="secondary" className="text-[10px]">{lr.type}</Badge>
                        </div>
                        <div className="grid gap-1 font-mono text-[11px] text-muted-foreground sm:grid-cols-2">
                          {lr.default_request && <div>defaultRequest: {formatQuantityMap(lr.default_request)}</div>}
                          {lr.default && <div>default: {formatQuantityMap(lr.default)}</div>}
                          {lr.min && <div>min: {formatQuantityMap(lr.min)}</div>}
                          {lr.max && <div>max: {formatQuantityMap(lr.max)}</div>}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            <K8sLabelsSection title={t('namespaces.columns.labels')} map={detail.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={detail.annotations} />
          </TabsContent>

          {canReadWorkloads && (
            <TabsContent value="events" className="space-y-3">
              <EventsListPanel events={events} loading={eventsLoading} />
            </TabsContent>
          )}

          <TabsContent value="yaml" className="space-y-2">
            <YamlEditorWithDiff
              key={`ns-yaml:${detail.name}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={`Namespace/${detail.name}`}
              onDryRun={async (nextYaml) => {
                await namespacesApi.applyYAML(clusterId, detail.name, nextYaml, true);
              }}
              onSave={async (nextYaml) => {
                try {
                  await namespacesApi.applyYAML(clusterId, detail.name, nextYaml);
                  toast.success(t('namespaces.toast.updated'));
                  onUpdated?.();
                  await refetch();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                  throw err;
                }
              }}
            />
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}

export function NamespaceDetailSheet({
  clusterId,
  namespaceName,
  open,
  onOpenChange,
  onUpdated,
  onNavigate,
}: {
  clusterId: string;
  namespaceName: string | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onUpdated?: () => void;
  onNavigate?: (path: string) => void;
}) {
  useCloseOnAiOpen(Boolean(open && namespaceName), () => onOpenChange(false));
  if (!namespaceName) return null;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="overflow-y-auto sm:max-w-2xl">
        {open && (
          <NamespaceDetailBody
            key={`${clusterId}:${namespaceName}`}
            clusterId={clusterId}
            namespaceName={namespaceName}
            onUpdated={onUpdated}
            onNavigate={onNavigate}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}
