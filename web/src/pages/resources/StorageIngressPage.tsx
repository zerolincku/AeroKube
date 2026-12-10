import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Expand, FileCode2, Globe, HardDriveDownload, Layers3, Lock,
  Sparkles, Star, Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi } from '@/api/modules/clusters';
import {
  k8sResourcesApi,
  type GatewayAPICapabilities, type IngressDetail, type IngressItem,
  type K8sEventItem, type PVCDetail, type PVCItem,
  type StorageClassDetail, type StorageClassItem,
} from '@/api/modules/k8sResources';
import { GatewayApiPanel, type GatewayApiTab } from './GatewayApiPanel';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, BatchActionBar, ClusterOnlySelector, ConfirmDeleteDialog,
  EventsListPanel, K8sDataTable, OverflowPillList, QuickActionButton, RowInspectDeleteActions,
  SearchInput, SelectFilter, YamlDetailSheet,
  type AutoRefreshInterval, type K8sColumn, type RowExtraAction,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

type ExtendedKind = 'ingresses' | 'pvcs' | 'storageclasses';
interface InspectTarget { kind: ExtendedKind; name: string; namespace?: string; }

const ROUTING_TABS = [
  { id: 'ingresses', label: 'Ingress' },
  { id: 'httproutes', label: 'HTTPRoute' },
  { id: 'gateways', label: 'Gateway' },
  { id: 'gatewayclasses', label: 'GatewayClass' },
  { id: 'grpcroutes', label: 'GRPCRoute' },
  { id: 'tcproutes', label: 'TCPRoute' },
  { id: 'tlsroutes', label: 'TLSRoute' },
  { id: 'referencegrants', label: 'ReferenceGrant' },
  { id: 'backendtlspolicies', label: 'BackendTLSPolicy' },
] as const;

function KVBadgeBlock({ title, map }: { title: string; map?: Record<string, string> }) {
  const entries = Object.entries(map ?? {});
  return (
    <div className="space-y-1.5">
      <div className="text-xs font-semibold text-muted-foreground">{title}</div>
      <div className="flex flex-wrap gap-1.5">
        {entries.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : entries.map(([k, v]) => (
          <Badge key={k} variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[11px] font-normal">{k}={v}</Badge>
        ))}
      </div>
    </div>
  );
}

function ResourceSummaryWithEvents({
  clusterId, namespace, kind, name, yamlEditor, children,
}: {
  clusterId: string; namespace?: string; kind: string; name: string; yamlEditor: ReactNode; children: ReactNode;
}) {
  const { t } = useTranslation();
  const targetKey = `${clusterId}:${namespace ?? ''}:${kind}:${name}`;
  const [prevKey, setPrevKey] = useState(targetKey);
  const [tab, setTab] = useState('summary');
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [loaded, setLoaded] = useState(false);

  if (targetKey !== prevKey) {
    setPrevKey(targetKey);
    setTab('summary');
    setEvents([]);
    setLoaded(false);
  }

  useEffect(() => {
    if (tab !== 'events' || loaded || loading) return;
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true);
      try {
        const res = namespace
          ? await k8sResourcesApi.listEvents(clusterId, namespace, { involved_kind: kind, involved_name: name, page_size: 50 })
          : await clustersApi.listClusterEvents(clusterId, { involved_kind: kind, involved_name: name, page_size: 50 });
        if (active) {
          setEvents(res.items ?? []);
          setLoaded(true);
        }
      } catch {
        if (active) {
          setEvents([]);
          setLoaded(true);
        }
      } finally {
        if (active) setLoading(false);
      }
    });
    return () => { active = false; };
  }, [tab, loaded, loading, clusterId, namespace, kind, name]);

  return (
    <Tabs value={tab} onValueChange={setTab} className="space-y-3">
      <TabsList>
        <TabsTrigger value="summary">{t('k8sResources.detail.tabInfo')}</TabsTrigger>
        <TabsTrigger value="events">{t('workloads.detail.tabEvents', { defaultValue: 'Events' })}</TabsTrigger>
        <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
      </TabsList>
      <TabsContent value="summary" className="space-y-4">
        {children}
      </TabsContent>
      <TabsContent value="events">
        <EventsListPanel events={events} loading={loading} showInvolvedFilter={false} />
      </TabsContent>
      <TabsContent value="yaml">
        {yamlEditor}
      </TabsContent>
    </Tabs>
  );
}

function StorageClassBoundPvcs({ clusterId, scName }: { clusterId: string; scName: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [pvcs, setPvcs] = useState<PVCItem[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      setLoading(true);
      try {
        const res = await k8sResourcesApi.listPVCs(clusterId, '_all', { page: 1, page_size: 200 });
        if (active) {
          setPvcs((res.items ?? []).filter((p) => p.storage_class === scName));
        }
      } catch {
        if (active) setPvcs([]);
      } finally {
        if (active) setLoading(false);
      }
    });
    return () => { active = false; };
  }, [clusterId, scName]);

  return (
    <div className="space-y-1.5">
      <div className="text-xs font-semibold text-muted-foreground">
        {t('k8sResources.scDetail.boundPvcs', { defaultValue: 'Bound PVCs ({{count}})', count: pvcs.length })}
      </div>
      {loading ? (
        <p className="text-xs text-muted-foreground">{t('rbac.loading')}</p>
      ) : pvcs.length === 0 ? (
        <p className="rounded-lg border py-3 text-center text-xs text-muted-foreground">
          {t('k8sResources.scDetail.noBoundPvcs', { defaultValue: 'No PVCs currently reference this StorageClass.' })}
        </p>
      ) : (
        <div className="divide-y rounded-lg border text-xs">
          {pvcs.slice(0, 20).map((p) => (
            <div key={`${p.namespace}/${p.name}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
              <button
                type="button"
                onClick={() => navigate(`${ROUTE_PATHS.PVCS}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(p.namespace)}&search=${encodeURIComponent(p.name)}`)}
                className="font-mono font-medium text-primary hover:underline"
              >
                {p.namespace}/{p.name}
              </button>
              <div className="flex items-center gap-2">
                <span className="font-mono text-muted-foreground">{p.capacity || '—'}</span>
                <StatusBadge status={p.status === 'Bound' ? 'ready' : p.status === 'Lost' ? 'failed' : 'pending'} dot label={p.status} />
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

const EXTENDED_KIND_LABELS: Record<ExtendedKind, string> = {
  ingresses: 'Ingress',
  pvcs: 'PersistentVolumeClaim',
  storageclasses: 'StorageClass',
};

function StorageIngressView({ resourceType }: { resourceType: ExtendedKind }) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const urlSearch = searchParams.get('search') ?? '';
  const [prevUrlSearch, setPrevUrlSearch] = useState(urlSearch);
  const [search, setSearch] = useState(urlSearch);
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [inspectTarget, setInspectTarget] = useState<InspectTarget | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<InspectTarget | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [routingTab, setRoutingTab] = useState<'ingresses' | GatewayApiTab>('ingresses');
  const [gatewayCaps, setGatewayCaps] = useState<GatewayAPICapabilities | null>(null);
  const [gatewayCapsLoading, setGatewayCapsLoading] = useState(false);
  const [gatewayRefreshNonce, setGatewayRefreshNonce] = useState(0);
  const [gatewayLoading, setGatewayLoading] = useState(false);

  const selectionScopeKey = `${selectedClusterId}:${selectedNamespace}:${resourceType}:${routingTab}:${debouncedSearch}:${statusFilter}:${page}`;
  const [selectionState, setSelectionState] = useState<{ scopeKey: string; keys: Set<string> }>({
    scopeKey: selectionScopeKey,
    keys: new Set(),
  });
  const selectedKeys = selectionState.scopeKey === selectionScopeKey ? selectionState.keys : new Set<string>();
  const setSelectedKeys = useCallback(
    (next: Set<string>) => setSelectionState({ scopeKey: selectionScopeKey, keys: next }),
    [selectionScopeKey],
  );
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);

  // PVC Resize modal state
  const [resizeTarget, setResizeTarget] = useState<{ namespace: string; name: string; current: string } | null>(null);
  const [resizeValue, setResizeValue] = useState('');
  const [resizing, setResizing] = useState(false);
  const [settingDefaultSc, setSettingDefaultSc] = useState<string | null>(null);

  if (urlSearch !== prevUrlSearch) {
    setPrevUrlSearch(urlSearch);
    setSearch(urlSearch);
    setPage(1);
  }

  const isGatewayTab = resourceType === 'ingresses' && routingTab !== 'ingresses';
  const isClusterScoped = resourceType === 'storageclasses' || (resourceType === 'ingresses' && routingTab === 'gatewayclasses');

  useEffect(() => {
    if (resourceType !== 'ingresses' || !selectedClusterId) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setGatewayCapsLoading(true);
      k8sResourcesApi.getGatewayAPIStatus(selectedClusterId)
        .then((res) => { if (active) setGatewayCaps(res); })
        .catch(() => { if (active) setGatewayCaps({ installed: false, gateway_class_version: '', gateway_version: '', http_route_version: '' }); })
        .finally(() => { if (active) setGatewayCapsLoading(false); });
    });
    return () => { active = false; };
  }, [resourceType, selectedClusterId, gatewayRefreshNonce]);

  const fetcher = useCallback(async () => {
    if (isGatewayTab || !selectedClusterId || (!isClusterScoped && !selectedNamespace)) {
      return { items: [] as (IngressItem | PVCItem | StorageClassItem)[], total: 0 };
    }
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined };
    if (resourceType === 'ingresses') return k8sResourcesApi.listIngresses(selectedClusterId, selectedNamespace, q);
    if (resourceType === 'pvcs') {
      return k8sResourcesApi.listPVCs(selectedClusterId, selectedNamespace, { ...q, status: statusFilter === 'all' ? undefined : statusFilter });
    }
    return k8sResourcesApi.listStorageClasses(selectedClusterId, q);
  }, [isGatewayTab, selectedClusterId, selectedNamespace, isClusterScoped, resourceType, page, pageSize, debouncedSearch, statusFilter]);

  const { data, loading, error, refetch, mutate } = useFetchData(fetcher, {
    requestKey: `${selectedClusterId}:${isClusterScoped ? 'cluster' : selectedNamespace}:${resourceType}:${isGatewayTab ? 'gw' : 'std'}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}`,
  });

  const handleRefresh = useCallback(() => {
    if (isGatewayTab) setGatewayRefreshNonce((n) => n + 1);
    else {
      void refetch();
      if (resourceType === 'ingresses') setGatewayRefreshNonce((n) => n + 1);
    }
  }, [isGatewayTab, refetch, resourceType]);

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const rowKey of Array.from(selectedKeys)) {
      const slash = rowKey.indexOf('/');
      const ns = resourceType !== 'storageclasses' && slash > 0 ? rowKey.slice(0, slash) : '';
      const name = resourceType !== 'storageclasses' && slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        if (resourceType === 'ingresses') await k8sResourcesApi.deleteIngress(selectedClusterId, ns, name);
        else if (resourceType === 'pvcs') await k8sResourcesApi.deletePVC(selectedClusterId, ns, name);
        else await k8sResourcesApi.deleteStorageClass(selectedClusterId, name);
        ok++;
      } catch {
        failed++;
      }
    }
    setBatchDeleting(false);
    setBatchDeleteOpen(false);
    setSelectedKeys(new Set());
    if (ok > 0) toast.success(t('k8sResources.batch.deletedCount', { defaultValue: 'Deleted {{count}} resource(s)', count: ok }));
    if (failed > 0) toast.error(t('k8sResources.batch.failedCount', { defaultValue: '{{count}} deletion(s) failed', count: failed }));
    void refetch();
  };

  const handleResizePVC = async () => {
    if (!selectedClusterId || !resizeTarget || !resizeValue.trim()) return;
    setResizing(true);
    try {
      await k8sResourcesApi.resizePVC(selectedClusterId, resizeTarget.namespace, resizeTarget.name, resizeValue.trim());
      toast.success(t('k8sResources.pvcDetail.resized', { defaultValue: 'Requested storage resize for "{{name}}"', name: resizeTarget.name }));
      setResizeTarget(null);
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setResizing(false);
    }
  };

  const handleSetDefaultSC = async (scName: string) => {
    if (!selectedClusterId) return;
    setSettingDefaultSc(scName);
    try {
      await k8sResourcesApi.setDefaultStorageClass(selectedClusterId, scName);
      toast.success(t('k8sResources.scDetail.setDefaultSuccess', { defaultValue: 'Set "{{name}}" as default StorageClass', name: scName }));
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setSettingDefaultSc(null);
    }
  };

  const diagnoseResource = (kind: ExtendedKind, name: string, namespace?: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind,
      kindLabel: EXTENDED_KIND_LABELS[kind],
      name,
      lang: i18n.language,
    }));
  };

  const nsCell = (ns: string) => <TruncatedBadge variant="secondary" text={ns} className="font-mono text-[11px] font-normal" />;
  const actionsCell = (kind: ExtendedKind, name: string, namespace?: string, compact = false, extraActions?: RowExtraAction[]) => (
    <RowInspectDeleteActions
      compact={compact}
      inspectLabel={name}
      deleteLabel={t('k8sResources.actions.delete', { name })}
      canWrite={canWrite}
      onDiagnose={canUseAI && selectedClusterId ? () => diagnoseResource(kind, name, namespace) : undefined}
      extraActions={extraActions}
      onInspect={() => setInspectTarget({ kind, name, namespace })}
      onDelete={() => setDeleteTarget({ kind, name, namespace })}
    />
  );

  // R1.4: Pass `&search=...` when serviceName is provided
  const goService = (ns: string, serviceName?: string) => {
    const searchQ = serviceName ? `&search=${encodeURIComponent(serviceName)}` : '';
    navigate(`${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}${searchQ}`);
  };
  const goSecret = (ns: string, secretName: string) =>
    navigate(`${ROUTE_PATHS.SECRETS}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}&search=${encodeURIComponent(secretName)}`);
  const goPod = (ns: string, podName: string) =>
    navigate(`${ROUTE_PATHS.PODS}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}&search=${encodeURIComponent(podName)}`);
  const goPV = (pvName: string) =>
    navigate(`/pvs?cluster=${encodeURIComponent(selectedClusterId)}&search=${encodeURIComponent(pvName)}`);
  const goStorageClass = (scName: string) =>
    navigate(`${ROUTE_PATHS.STORAGECLASSES}?cluster=${encodeURIComponent(selectedClusterId)}&search=${encodeURIComponent(scName)}`);

  const ingressCols: K8sColumn<IngressItem>[] = [
    {
      header: t('k8sResources.ingressColumns.name'), headClassName: 'w-[16%]', sortKey: 'name',
      render: (ing) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={ing.name} mono onClick={() => setInspectTarget({ kind: 'ingresses', name: ing.name, namespace: ing.namespace })} className="font-medium hover:text-primary hover:underline" />
          {ing.tls && <Badge variant="secondary" className="shrink-0 gap-0.5 px-1.5 text-[10px]"><Lock className="h-2.5 w-2.5" />TLS</Badge>}
        </div>
      ),
    },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (ing) => nsCell(ing.namespace) },
    { header: t('k8sResources.ingressColumns.class'), headClassName: 'w-[11%]', sortKey: 'ingress_class', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (ing) => ing.ingress_class || '—' },
    {
      header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[18%]',
      render: (ing) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {ing.hosts.length > 0 ? ing.hosts.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">*</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.ingressColumns.rules'), headClassName: 'w-[21%]',
      render: (ing) => (
        <OverflowPillList
          items={ing.rules} max={2} empty="" title={t('k8sResources.ingressColumns.rules')} popoverWidth="w-96" layout="col"
          renderItem={(r, i) => (
            <button key={`${r.service_name}-${i}`} type="button" onClick={() => goService(ing.namespace, r.service_name)} className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] hover:border-primary hover:text-primary">
              {r.path || '/'} → {r.service_name}:{r.service_port}
            </button>
          )}
          renderPopoverItem={(r, i) => (
            <button key={`${r.service_name}-${i}`} type="button" onClick={() => goService(ing.namespace, r.service_name)} className="w-full cursor-pointer break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] hover:border-primary hover:text-primary">
              {r.path || '/'} → {r.service_name}:{r.service_port}
            </button>
          )}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[13%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (ing) => formatDateTime(ing.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (ing) => actionsCell('ingresses', ing.name, ing.namespace) },
  ];

  const pvcCols: K8sColumn<PVCItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (p) => <TruncatedText text={p.name} mono onClick={() => setInspectTarget({ kind: 'pvcs', name: p.name, namespace: p.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (p) => nsCell(p.namespace) },
    { header: t('workloads.columns.status'), headClassName: 'w-[10%]', sortKey: 'status', render: (p) => <StatusBadge status={p.status === 'Bound' ? 'ready' : p.status === 'Lost' ? 'failed' : 'pending'} dot label={t(`k8sResources.pvcStatus.${p.status.toLowerCase()}`, { defaultValue: p.status })} /> },
    { header: t('k8sResources.pvcColumns.capacity'), headClassName: 'w-[8%]', sortKey: 'capacity', cellClassName: 'font-mono text-xs font-medium', render: (p) => p.capacity || '—' },
    { header: t('k8sResources.pvcColumns.accessModes'), headClassName: 'w-[10%]', render: (p) => <div className="flex flex-wrap gap-1">{p.access_modes.map((m) => <Badge key={m} variant="outline" className="font-mono text-[10px]">{m}</Badge>)}</div> },
    {
      header: t('k8sResources.pvcColumns.storageClass'), headClassName: 'w-[12%]', sortKey: 'storage_class',
      render: (p) => p.storage_class ? (
        <button type="button" onClick={() => goStorageClass(p.storage_class)} className="max-w-full truncate font-mono text-xs text-primary hover:underline">
          {p.storage_class}
        </button>
      ) : <span className="text-xs text-muted-foreground">—</span>,
    },
    {
      header: t('k8sResources.pvcColumns.mountedBy'), headClassName: 'w-[13%]',
      render: (p) => (
        <OverflowPillList
          items={p.mounted_by} max={1} title={t('k8sResources.pvcColumns.mountedBy')}
          renderItem={(pod) => (
            <button key={pod} type="button" onClick={() => goPod(p.namespace, pod)} className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] text-primary hover:underline">
              {pod}
            </button>
          )}
          renderPopoverItem={(pod) => (
            <button key={pod} type="button" onClick={() => goPod(p.namespace, pod)} className="w-full break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] text-primary hover:underline">
              {pod}
            </button>
          )}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (p) => formatDateTime(p.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[8%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (p) => actionsCell(
        'pvcs',
        p.name,
        p.namespace,
        true,
        canWrite ? [{
          key: 'resize',
          label: t('k8sResources.pvcDetail.resizeAction', { defaultValue: 'Resize PVC' }),
          icon: <Expand className="h-4 w-4" />,
          onClick: () => { setResizeTarget({ namespace: p.namespace, name: p.name, current: p.capacity || '1Gi' }); setResizeValue(p.capacity || '1Gi'); },
        }] : undefined,
      ),
    },
  ];

  const scCols: K8sColumn<StorageClassItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[22%]', sortKey: 'name',
      render: (sc) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={sc.name} mono onClick={() => setInspectTarget({ kind: 'storageclasses', name: sc.name })} className="font-medium hover:text-primary hover:underline" />
          {sc.is_default && <Badge variant="secondary" className="shrink-0 text-[10px]">{t('k8sResources.scDefault')}</Badge>}
        </div>
      ),
    },
    { header: t('k8sResources.scColumns.provisioner'), headClassName: 'w-[25%]', sortKey: 'provisioner', cellClassName: 'text-xs text-muted-foreground', render: (sc) => <TruncatedText text={sc.provisioner} mono /> },
    { header: t('k8sResources.scColumns.reclaimPolicy'), headClassName: 'w-[11%]', sortKey: 'reclaim_policy', cellClassName: 'font-mono text-xs', render: (sc) => sc.reclaim_policy },
    { header: t('k8sResources.scColumns.bindingMode'), headClassName: 'w-[15%]', sortKey: 'volume_binding_mode', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (sc) => sc.volume_binding_mode },
    { header: t('k8sResources.scColumns.expansion'), headClassName: 'w-[8%]', cellClassName: 'text-xs', render: (sc) => <Badge variant={sc.allow_volume_expansion ? 'secondary' : 'outline'} className="text-[10px]">{sc.allow_volume_expansion ? t('rbac.audit.yes') : t('rbac.audit.no')}</Badge> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (sc) => formatDateTime(sc.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[9%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (sc) => actionsCell(
        'storageclasses',
        sc.name,
        undefined,
        true,
        canWrite && !sc.is_default ? [{
          key: 'set-default',
          label: t('k8sResources.scDetail.setDefault', { defaultValue: 'Set as Default' }),
          icon: <Star className="h-4 w-4" />,
          disabled: settingDefaultSc === sc.name,
          onClick: () => void handleSetDefaultSC(sc.name),
        }] : undefined,
      ),
    },
  ];

  const renderDetailBody = (detail: IngressDetail | PVCDetail | StorageClassDetail, yamlEditor: ReactNode) => {
    if (!inspectTarget) return null;
    if (inspectTarget.kind === 'ingresses') {
      const ing = detail as IngressDetail;
      return (
        <ResourceSummaryWithEvents clusterId={selectedClusterId} namespace={ing.namespace} kind="Ingress" name={ing.name} yamlEditor={yamlEditor}>
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
            <div><dt className="text-muted-foreground">{t('k8sResources.ingressColumns.class')}</dt><dd className="mt-1 font-mono font-medium">{ing.ingress_class || '—'}</dd></div>
            <div><dt className="text-muted-foreground">{t('k8sResources.detail.addresses', { defaultValue: 'LoadBalancer Addresses' })}</dt><dd className="mt-1 font-mono">{ing.addresses.length ? ing.addresses.join(', ') : '—'}</dd></div>
            <div><dt className="text-muted-foreground">{t('k8sResources.ingressColumns.hosts')}</dt><dd className="mt-1 font-mono">{ing.hosts.length ? ing.hosts.join(', ') : '*'}</dd></div>
            <div><dt className="text-muted-foreground">{t('k8sResources.ingressDetail.tlsHosts', { defaultValue: 'TLS Hosts' })}</dt><dd className="mt-1 font-mono">{ing.tls_hosts.length ? ing.tls_hosts.join(', ') : '—'}</dd></div>
          </dl>

          {ing.tls_secrets && ing.tls_secrets.length > 0 && (
            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.ingressDetail.tlsSecrets', { defaultValue: 'TLS Secrets' })}</div>
              <div className="flex flex-wrap gap-1.5">
                {ing.tls_secrets.map((secName) => (
                  <button
                    key={secName}
                    type="button"
                    onClick={() => goSecret(ing.namespace, secName)}
                    className="inline-flex items-center gap-1 rounded border bg-muted/40 px-2 py-0.5 font-mono text-xs text-primary hover:border-primary"
                  >
                    <Lock className="h-3 w-3" />{secName}
                  </button>
                ))}
              </div>
            </div>
          )}

          <div className="space-y-2">
            <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.ingressColumns.rules')} ({ing.rules.length})</div>
            <div className="divide-y rounded-lg border text-xs">
              {ing.rules.length === 0 ? <p className="p-3 text-center text-muted-foreground">—</p> : ing.rules.map((r, i) => (
                <div key={i} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                  <div className="font-mono">
                    <span className="font-semibold">{r.host || '*'}</span>
                    <span className="text-muted-foreground">{r.path || '/'}</span>
                    <Badge variant="outline" className="ml-2 text-[10px]">{r.path_type || 'Prefix'}</Badge>
                  </div>
                  <button
                    type="button"
                    onClick={() => goService(ing.namespace, r.service_name)}
                    className="font-mono text-primary hover:underline"
                  >
                    {r.service_name}:{r.service_port}
                  </button>
                </div>
              ))}
            </div>
          </div>

          {ing.backend_healths && ing.backend_healths.length > 0 && (
            <div className="space-y-2">
              <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.ingressDetail.backendHealth', { defaultValue: 'Backend Service Health' })}</div>
              <div className="divide-y rounded-lg border text-xs">
                {ing.backend_healths.map((bh, i) => (
                  <div key={`${bh.service_name}-${i}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <button
                      type="button"
                      onClick={() => goService(ing.namespace, bh.service_name)}
                      className="font-mono font-medium text-primary hover:underline"
                    >
                      {bh.service_name}{bh.service_port ? `:${bh.service_port}` : ''}
                    </button>
                    <div className="flex items-center gap-2">
                      {!bh.exists ? (
                        <StatusBadge status="failed" dot label={t('k8sResources.ingressDetail.serviceMissing', { defaultValue: 'Service Not Found' })} />
                      ) : (
                        <StatusBadge
                          status={bh.ready_endpoints > 0 ? 'ready' : 'pending'}
                          dot
                          label={t('k8sResources.ingressDetail.endpointsReadyCount', {
                            defaultValue: '{{ready}}/{{total}} Ready',
                            ready: bh.ready_endpoints,
                            total: bh.total_endpoints,
                          })}
                        />
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <KVBadgeBlock title={t('namespaces.columns.labels')} map={ing.labels} />
          <KVBadgeBlock title={t('namespaces.detail.annotations')} map={ing.annotations} />
        </ResourceSummaryWithEvents>
      );
    }

    if (inspectTarget.kind === 'pvcs') {
      const p = detail as PVCDetail;
      return (
        <ResourceSummaryWithEvents clusterId={selectedClusterId} namespace={p.namespace} kind="PersistentVolumeClaim" name={p.name} yamlEditor={yamlEditor}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <StatusBadge status={p.status === 'Bound' ? 'ready' : p.status === 'Lost' ? 'failed' : 'pending'} dot label={p.status} />
          </div>
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
            <div><dt className="text-muted-foreground">{t('k8sResources.pvcDetail.requestedStorage', { defaultValue: 'Requested' })}</dt><dd className="mt-1 font-mono font-medium">{p.requested_storage || '—'}</dd></div>
            <div><dt className="text-muted-foreground">{t('k8sResources.pvcColumns.capacity')}</dt><dd className="mt-1 font-mono font-medium">{p.capacity || '—'}</dd></div>
            <div>
              <dt className="text-muted-foreground">{t('k8sResources.pvcDetail.volumeName', { defaultValue: 'Bound Volume (PV)' })}</dt>
              <dd className="mt-1 font-mono">
                {p.volume_name ? <button type="button" onClick={() => goPV(p.volume_name)} className="text-primary hover:underline">{p.volume_name}</button> : '—'}
              </dd>
            </div>
            <div>
              <dt className="text-muted-foreground">{t('k8sResources.pvcColumns.storageClass')}</dt>
              <dd className="mt-1 font-mono">
                {p.storage_class ? <button type="button" onClick={() => goStorageClass(p.storage_class)} className="text-primary hover:underline">{p.storage_class}</button> : '—'}
              </dd>
            </div>
            <div><dt className="text-muted-foreground">{t('k8sResources.pvcDetail.volumeMode', { defaultValue: 'Volume Mode' })}</dt><dd className="mt-1 font-mono">{p.volume_mode || 'Filesystem'}</dd></div>
            <div><dt className="text-muted-foreground">{t('k8sResources.pvcColumns.accessModes')}</dt><dd className="mt-1 font-mono">{p.access_modes.join(', ') || '—'}</dd></div>
          </dl>

          <div className="space-y-1.5">
            <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.pvcColumns.mountedBy')}</div>
            {p.mounted_by.length === 0 ? <p className="text-xs text-muted-foreground">—</p> : (
              <div className="flex flex-wrap gap-1.5">
                {p.mounted_by.map((pod) => (
                  <button key={pod} type="button" onClick={() => goPod(p.namespace, pod)} className="rounded border bg-muted/40 px-2 py-0.5 font-mono text-xs text-primary hover:border-primary">
                    {pod}
                  </button>
                ))}
              </div>
            )}
          </div>

          {p.conditions && p.conditions.length > 0 && (
            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-muted-foreground">{t('workloads.detail.conditions', { defaultValue: 'Conditions' })}</div>
              <div className="divide-y rounded-lg border text-xs">
                {p.conditions.map((c, idx) => (
                  <div key={`${c.type}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <span className="font-mono font-semibold">{c.type}</span>
                    <div className="flex items-center gap-2">
                      {c.message && <span className="text-muted-foreground">{c.message}</span>}
                      <Badge variant="outline" className="text-[10px]">{c.status}</Badge>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <KVBadgeBlock title={t('namespaces.columns.labels')} map={p.labels} />
          <KVBadgeBlock title={t('namespaces.detail.annotations')} map={p.annotations} />
        </ResourceSummaryWithEvents>
      );
    }

    const sc = detail as StorageClassDetail;
    return (
      <ResourceSummaryWithEvents clusterId={selectedClusterId} kind="StorageClass" name={sc.name} yamlEditor={yamlEditor}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Badge variant={sc.is_default ? 'default' : 'outline'} className="text-xs">
              {sc.is_default ? t('k8sResources.scDefault') : t('k8sResources.scDetail.nonDefault', { defaultValue: 'Non-default' })}
            </Badge>
          </div>
        </div>
        <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
          <div><dt className="text-muted-foreground">{t('k8sResources.scColumns.provisioner')}</dt><dd className="mt-1 font-mono font-medium">{sc.provisioner}</dd></div>
          <div><dt className="text-muted-foreground">{t('k8sResources.scColumns.reclaimPolicy')}</dt><dd className="mt-1 font-mono">{sc.reclaim_policy}</dd></div>
          <div><dt className="text-muted-foreground">{t('k8sResources.scColumns.bindingMode')}</dt><dd className="mt-1 font-mono">{sc.volume_binding_mode}</dd></div>
          <div><dt className="text-muted-foreground">{t('k8sResources.scColumns.expansion')}</dt><dd className="mt-1 font-mono">{sc.allow_volume_expansion ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
          <div className="sm:col-span-2"><dt className="text-muted-foreground">{t('k8sResources.scDetail.mountOptions', { defaultValue: 'Mount Options' })}</dt><dd className="mt-1 font-mono">{sc.mount_options.length ? sc.mount_options.join(', ') : '—'}</dd></div>
        </dl>
        <KVBadgeBlock title={t('k8sResources.scDetail.parameters', { defaultValue: 'Parameters' })} map={sc.parameters} />
        <StorageClassBoundPvcs clusterId={selectedClusterId} scName={sc.name} />
        <KVBadgeBlock title={t('namespaces.columns.labels')} map={sc.labels} />
        <KVBadgeBlock title={t('namespaces.detail.annotations')} map={sc.annotations} />
      </ResourceSummaryWithEvents>
    );
  };

  const emptyIcon = resourceType === 'ingresses' ? <Globe className="h-6 w-6 text-muted-foreground" /> : resourceType === 'pvcs' ? <HardDriveDownload className="h-6 w-6 text-muted-foreground" /> : <Layers3 className="h-6 w-6 text-muted-foreground" />;
  const rowKeyFn = (it: IngressItem | PVCItem | StorageClassItem) => ('namespace' in it ? `${it.namespace}/${it.name}` : it.name);

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`k8sResources.pages.${resourceType}.title`)} description={t(`k8sResources.pages.${resourceType}.subtitle`)}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={handleRefresh} disabled={!selectedClusterId} />
            {isClusterScoped ? (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onRefresh={handleRefresh} refreshing={isGatewayTab ? gatewayLoading : loading}
                ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('common.refresh')}
              />
            ) : (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
                onRefresh={handleRefresh} refreshing={isGatewayTab ? gatewayLoading : loading}
              />
            )}
            {canWrite && selectedClusterId && (
              <>
                <Button size="sm" variant={resourceType === 'ingresses' ? 'outline' : 'default'} onClick={() => setApplyOpen(true)}>
                  <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
                </Button>
                <Button size="sm" onClick={() => setWizardOpen(true)}>
                  <Sparkles className="mr-1.5 h-4 w-4" />{t('k8sResources.wizard.button')}
                </Button>
              </>
            )}
          </div>
        )}
      </PageHeader>

      {resourceType === 'ingresses' && clusters.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex flex-wrap items-center rounded-lg border bg-muted/40 p-1">
            {ROUTING_TABS.map((tabItem) => (
              <button
                key={tabItem.id} type="button" onClick={() => setRoutingTab(tabItem.id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${routingTab === tabItem.id ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
              >
                <span>{tabItem.label}</span>
                {tabItem.id === 'httproutes' && gatewayCaps?.http_route_version && (
                  <span className="rounded bg-primary/10 px-1 py-0.2 font-mono text-[10px] text-primary">{gatewayCaps.http_route_version}</span>
                )}
              </button>
            ))}
          </div>
          {gatewayCaps?.installed && <span className="text-xs text-muted-foreground">{t('k8sResources.gatewayApi.detectedBadge')}</span>}
        </div>
      )}

      {!isGatewayTab && <ErrorNotice error={error} retry={() => void refetch()} />}

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : isGatewayTab ? (
        <GatewayApiPanel
          key={routingTab}
          tab={routingTab as GatewayApiTab} clusterId={selectedClusterId} namespace={selectedNamespace}
          canWrite={canWrite} capabilities={gatewayCaps} capabilitiesLoading={gatewayCapsLoading}
          refreshNonce={gatewayRefreshNonce} onLoadingChange={setGatewayLoading}
        />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t(`k8sResources.pages.${resourceType}.searchPlaceholder`)} />
            {resourceType === 'pvcs' && (
              <SelectFilter
                value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('workloads.columns.status')}
                options={[
                  { value: 'all', label: t('workloads.allStatuses') },
                  { value: 'Bound', label: t('k8sResources.pvcStatus.bound') },
                  { value: 'Pending', label: t('k8sResources.pvcStatus.pending') },
                  { value: 'Lost', label: t('k8sResources.pvcStatus.lost') },
                  { value: 'Terminating', label: t('k8sResources.pvcStatus.terminating', { defaultValue: 'Terminating' }) },
                ]}
              />
            )}
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />
                  {t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          {resourceType === 'ingresses' ? (
            <K8sDataTable columns={ingressCols} items={items as IngressItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : resourceType === 'pvcs' ? (
            <K8sDataTable columns={pvcCols} items={items as PVCItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} minWidth="min-w-[1160px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : (
            <K8sDataTable columns={scCols} items={items as StorageClassItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} minWidth="min-w-[940px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          )}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<IngressDetail | PVCDetail | StorageClassDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${selectedClusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget?.name ?? ''}
        resourceLabel={inspectTarget ? `${inspectTarget.kind}/${inspectTarget.name}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseResource(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace) : undefined}
        renderHeaderActions={canWrite && inspectTarget ? (detail) => {
          if (!detail) return null;
          if (inspectTarget.kind === 'pvcs') {
            const p = detail as PVCDetail;
            return (
              <QuickActionButton
                tone="sky"
                onClick={() => { setResizeTarget({ namespace: p.namespace, name: p.name, current: p.capacity || p.requested_storage || '1Gi' }); setResizeValue(p.capacity || p.requested_storage || '1Gi'); }}
              >
                <Expand className="mr-1.5 h-3.5 w-3.5" />
                {t('k8sResources.pvcDetail.resizeAction', { defaultValue: 'Resize PVC' })}
              </QuickActionButton>
            );
          }
          if (inspectTarget.kind === 'storageclasses') {
            const sc = detail as StorageClassDetail;
            if (sc.is_default) return null;
            return (
              <QuickActionButton tone="amber" disabled={settingDefaultSc === sc.name} onClick={() => void handleSetDefaultSC(sc.name)}>
                <Star className="mr-1.5 h-3.5 w-3.5" />
                {t('k8sResources.scDetail.setDefault', { defaultValue: 'Set as Default' })}
              </QuickActionButton>
            );
          }
          return null;
        } : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() =>
          inspectTarget?.kind === 'ingresses'
            ? k8sResourcesApi.getIngress(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name)
            : inspectTarget?.kind === 'pvcs'
            ? k8sResourcesApi.getPVC(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name)
            : k8sResourcesApi.getStorageClass(selectedClusterId, inspectTarget?.name ?? '')
        }
        save={(nextYaml) =>
          inspectTarget?.kind === 'ingresses'
            ? k8sResourcesApi.applyIngressYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml)
            : inspectTarget?.kind === 'pvcs'
            ? k8sResourcesApi.applyPVCYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml)
            : k8sResourcesApi.applyStorageClassYAML(selectedClusterId, inspectTarget?.name ?? '', nextYaml)
        }
        onDryRun={canWrite && inspectTarget ? async (nextYaml) => {
          if (inspectTarget.kind === 'ingresses') await k8sResourcesApi.applyIngressYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml, true);
          else if (inspectTarget.kind === 'pvcs') await k8sResourcesApi.applyPVCYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml, true);
          else await k8sResourcesApi.applyStorageClassYAML(selectedClusterId, inspectTarget.name, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderBody={renderDetailBody}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      {/* Resize PVC Dialog */}
      <Dialog open={Boolean(resizeTarget)} onOpenChange={(o) => { if (!o && !resizing) setResizeTarget(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('k8sResources.pvcDetail.resizeTitle', { defaultValue: 'Resize PVC · {{name}}', name: resizeTarget?.name ?? '' })}</DialogTitle>
            <DialogDescription>
              {t('k8sResources.pvcDetail.resizeDesc', { defaultValue: 'Current capacity: {{current}}. Only storage expansion is supported by Kubernetes CSI/provisioner.', current: resizeTarget?.current ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2 py-2">
            <Label htmlFor="pvc-resize-input">{t('k8sResources.pvcDetail.newSize', { defaultValue: 'Target Storage Size' })}</Label>
            <Input
              id="pvc-resize-input"
              value={resizeValue}
              onChange={(e) => setResizeValue(e.target.value)}
              placeholder="e.g., 20Gi"
              className="font-mono"
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={resizing} onClick={() => setResizeTarget(null)}>{t('common.actions.cancel')}</Button>
            <Button type="button" disabled={resizing || !resizeValue.trim()} onClick={() => void handleResizePVC()}>
              {resizing ? t('yamlEditor.applying') : t('k8sResources.pvcDetail.resizeConfirm', { defaultValue: 'Expand PVC' })}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={handleRefresh} />
      <ResourceCreateWizardDialog
        open={wizardOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        namespaces={namespaces.map((ns) => ns.name)}
        initialKind={resourceType === 'pvcs' ? 'PersistentVolumeClaim' : resourceType === 'storageclasses' ? 'StorageClass' : 'Ingress'}
        onOpenChange={setWizardOpen}
        onCreated={() => void refetch()}
      />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget || !selectedClusterId) return;
          setDeleting(true);
          try {
            if (deleteTarget.kind === 'ingresses') await k8sResourcesApi.deleteIngress(selectedClusterId, deleteTarget.namespace ?? '', deleteTarget.name);
            else if (deleteTarget.kind === 'pvcs') await k8sResourcesApi.deletePVC(selectedClusterId, deleteTarget.namespace ?? '', deleteTarget.name);
            else await k8sResourcesApi.deleteStorageClass(selectedClusterId, deleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const next = prev.items.filter((it) => !('namespace' in it ? it.namespace === (deleteTarget.namespace ?? '') && it.name === deleteTarget.name : it.name === deleteTarget.name));
              return { ...prev, items: next, total: Math.max(0, prev.total - (prev.items.length - next.length)) };
            });
            toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void refetch();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={batchDeleteOpen}
        title={t('k8sResources.batch.deleteTitle', { defaultValue: 'Delete Selected Resources' })}
        description={t('k8sResources.batch.deleteConfirm', { defaultValue: 'Permanently delete {{count}} selected resource(s)?', count: selectedKeys.size })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={batchDeleting}
        onClose={() => setBatchDeleteOpen(false)}
        onConfirm={handleBatchDelete}
      />
    </div>
  );
}

export function IngressListPage() { return <StorageIngressView resourceType="ingresses" />; }
export function PVCListPage() { return <StorageIngressView resourceType="pvcs" />; }
export function StorageClassListPage() { return <StorageIngressView resourceType="storageclasses" />; }
