import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Globe, Layers3, List, Network, Shield, Trash2 } from 'lucide-react';
import {
  GatewayGlobalTopologyView,
  HTTPRouteRulesCell,
  HTTPRouteRulesView,
  HTTPRouteTopologyDialog,
} from './HTTPRouteDisplay';
import { toast } from 'sonner';
import { clustersApi } from '@/api/modules/clusters';
import {
  k8sResourcesApi,
  type BackendTLSPolicyDetail, type BackendTLSPolicyItem,
  type GatewayAPICapabilities, type GatewayClassDetail, type GatewayClassItem,
  type GatewayDetail, type GatewayItem, type GatewayParentRefInfo,
  type GRPCRouteDetail, type GRPCRouteItem,
  type HTTPRouteBackendInfo, type HTTPRouteDetail, type HTTPRouteItem,
  type K8sEventItem,
  type ReferenceGrantDetail, type ReferenceGrantItem,
  type TCPRouteDetail, type TCPRouteItem,
  type TLSRouteDetail, type TLSRouteItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { useFetchData } from '@/hooks/use-fetch-data';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { ErrorNotice } from '@/components/rbac/shared';
import {
  BatchActionBar, ConfirmDeleteDialog, EventsListPanel, K8sAnnotationsSection, K8sDataTable,
  K8sLabelsSection, OverflowPillList, QuickActionButton, RowInspectDeleteActions, SearchInput, YamlDetailSheet,
  type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Card, CardContent } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

export type GatewayApiTab =
  | 'httproutes'
  | 'gateways'
  | 'gatewayclasses'
  | 'grpcroutes'
  | 'tcproutes'
  | 'tlsroutes'
  | 'referencegrants'
  | 'backendtlspolicies';

type GatewayAnyItem =
  | HTTPRouteItem
  | GatewayItem
  | GatewayClassItem
  | GRPCRouteItem
  | TCPRouteItem
  | TLSRouteItem
  | ReferenceGrantItem
  | BackendTLSPolicyItem;

type GatewayAnyDetail =
  | HTTPRouteDetail
  | GatewayDetail
  | GatewayClassDetail
  | GRPCRouteDetail
  | TCPRouteDetail
  | TLSRouteDetail
  | ReferenceGrantDetail
  | BackendTLSPolicyDetail;

interface InspectTarget { kind: GatewayApiTab; name: string; namespace?: string; }

const KIND_LABELS: Record<GatewayApiTab, string> = {
  httproutes: 'HTTPRoute',
  gateways: 'Gateway',
  gatewayclasses: 'GatewayClass',
  grpcroutes: 'GRPCRoute',
  tcproutes: 'TCPRoute',
  tlsroutes: 'TLSRoute',
  referencegrants: 'ReferenceGrant',
  backendtlspolicies: 'BackendTLSPolicy',
};

function getCapabilityVersion(capabilities: GatewayAPICapabilities | null, tab: GatewayApiTab): string | undefined {
  if (!capabilities) return undefined;
  switch (tab) {
    case 'httproutes': return capabilities.http_route_version;
    case 'gateways': return capabilities.gateway_version;
    case 'gatewayclasses': return capabilities.gateway_class_version;
    case 'grpcroutes': return capabilities.grpc_route_version;
    case 'tcproutes': return capabilities.tcp_route_version;
    case 'tlsroutes': return capabilities.tls_route_version;
    case 'referencegrants': return capabilities.reference_grant_version;
    case 'backendtlspolicies': return capabilities.backend_tls_policy_version;
  }
}

function GatewaySummaryWithEvents({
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

function RouteStatusBadges({ accepted, resolvedRefs }: { accepted: boolean; resolvedRefs: boolean }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-wrap gap-1">
      <StatusBadge
        status={accepted ? 'ready' : 'pending'}
        dot
        label={t(accepted ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')}
      />
      <StatusBadge
        status={resolvedRefs ? 'ready' : 'failed'}
        dot
        label={resolvedRefs
          ? t('k8sResources.gatewayApi.status.resolvedRefs', { defaultValue: 'Refs OK' })
          : t('k8sResources.gatewayApi.status.unresolvedRefs', { defaultValue: 'Refs Error' })}
      />
    </div>
  );
}

function ParentRefsList({ parentRefs }: { parentRefs: GatewayParentRefInfo[] }) {
  const { t } = useTranslation();
  if (parentRefs.length === 0) return <p className="text-xs text-muted-foreground">—</p>;
  return (
    <div className="divide-y rounded-lg border text-xs">
      {parentRefs.map((p, idx) => (
        <div key={`${p.namespace}/${p.name}/${p.section_name}-${idx}`} className="space-y-1 px-3 py-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-mono font-semibold">
              {p.namespace ? `${p.namespace}/` : ''}{p.name}{p.section_name ? `:${p.section_name}` : ''}
            </span>
            <RouteStatusBadges accepted={p.accepted} resolvedRefs={p.resolved_refs} />
          </div>
          {(p.status_reason || p.status_message) && (
            <div className="font-mono text-[11px] text-muted-foreground">
              {p.status_reason && <span className="mr-1.5 font-semibold text-foreground">{p.status_reason}:</span>}
              <span>{p.status_message || t('common.error')}</span>
            </div>
          )}
        </div>
      ))}
    </div>
  );
}

function BackendsList({
  backends, routeNamespace, onJumpService,
}: {
  backends: HTTPRouteBackendInfo[]; routeNamespace: string; onJumpService: (ns: string, name: string) => void;
}) {
  if (backends.length === 0) return <span className="text-xs text-muted-foreground">—</span>;
  return (
    <div className="flex flex-wrap gap-1.5">
      {backends.map((b, idx) => {
        const label = `${b.kind || 'Service'}:${b.namespace ? `${b.namespace}/` : ''}${b.name}${b.port ? `:${b.port}` : ''}${b.weight ? ` (w=${b.weight})` : ''}`;
        return b.kind === 'Service' || !b.kind ? (
          <button
            key={`${b.name}-${idx}`}
            type="button"
            onClick={() => onJumpService(b.namespace || routeNamespace, b.name)}
            className="rounded border bg-muted/40 px-2 py-0.5 font-mono text-[11px] text-primary hover:border-primary hover:bg-muted"
          >
            {label}
          </button>
        ) : (
          <Badge key={`${b.name}-${idx}`} variant="outline" className="font-mono text-[11px]">{label}</Badge>
        );
      })}
    </div>
  );
}

export function GatewayApiPanel({
  tab, clusterId, namespace, canWrite, capabilities, capabilitiesLoading, refreshNonce, onLoadingChange,
}: {
  tab: GatewayApiTab; clusterId: string; namespace: string; canWrite: boolean;
  capabilities: GatewayAPICapabilities | null; capabilitiesLoading: boolean;
  refreshNonce: number; onLoadingChange?: (loading: boolean) => void;
}) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canUseAI = can(identity, 'ai.use');

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const pageScopeKey = `${clusterId}:${namespace}:${tab}`;
  const [pageState, setPageState] = useState({ scopeKey: pageScopeKey, page: 1 });
  const page = pageState.scopeKey === pageScopeKey ? pageState.page : 1;
  const setPage = useCallback(
    (next: number) => setPageState({ scopeKey: pageScopeKey, page: next }),
    [pageScopeKey],
  );
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const selectionScopeKey = `${clusterId}:${namespace}:${tab}:${debouncedSearch}:${page}`;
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

  const [inspectTarget, setInspectTarget] = useState<InspectTarget | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ namespace: string; name: string; detail?: HTTPRouteDetail | null } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<InspectTarget | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [viewMode, setViewMode] = useState<'list' | 'topology'>('list');
  const supportsGlobalTopology = tab !== 'referencegrants' && tab !== 'backendtlspolicies';
  const showTopologyView = supportsGlobalTopology && viewMode === 'topology';

  const isClusterScoped = tab === 'gatewayclasses';
  const apiVersion = getCapabilityVersion(capabilities, tab);
  const versionAvailable = Boolean(apiVersion);

  const fetcher = useCallback(async () => {
    if (!clusterId || !versionAvailable) return { tab, items: [] as GatewayAnyItem[], total: 0 };
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (tab === 'httproutes') return { tab, ...(await k8sResourcesApi.listHTTPRoutes(clusterId, namespace, q)) };
    if (tab === 'gateways') return { tab, ...(await k8sResourcesApi.listGateways(clusterId, namespace, q)) };
    if (tab === 'gatewayclasses') return { tab, ...(await k8sResourcesApi.listGatewayClasses(clusterId, q)) };
    if (tab === 'grpcroutes') return { tab, ...(await k8sResourcesApi.listGRPCRoutes(clusterId, namespace, q)) };
    if (tab === 'tcproutes') return { tab, ...(await k8sResourcesApi.listTCPRoutes(clusterId, namespace, q)) };
    if (tab === 'tlsroutes') return { tab, ...(await k8sResourcesApi.listTLSRoutes(clusterId, namespace, q)) };
    if (tab === 'referencegrants') return { tab, ...(await k8sResourcesApi.listReferenceGrants(clusterId, namespace, q)) };
    return { tab, ...(await k8sResourcesApi.listBackendTLSPolicies(clusterId, namespace, q)) };
  }, [clusterId, namespace, tab, versionAvailable, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `${clusterId}:${isClusterScoped ? 'cluster' : namespace}:${tab}:${versionAvailable}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}:${refreshNonce}`,
  });

  useEffect(() => { onLoadingChange?.(loading || capabilitiesLoading); }, [loading, capabilitiesLoading, onLoadingChange]);

  const items = data?.tab === tab ? data.items : [];
  const total = data?.tab === tab ? data.total : 0;

  if (!capabilitiesLoading && !versionAvailable) {
    return (
      <Card className="overflow-hidden shadow-none">
        <CardContent className="py-12">
          <EmptyState
            icon={<Network className="h-6 w-6 text-muted-foreground" />}
            title={t('k8sResources.gatewayApi.notInstalledKindTitle', { defaultValue: '{{kind}} CRD not installed', kind: KIND_LABELS[tab] })}
            description={t('k8sResources.gatewayApi.notInstalledDesc')}
          />
        </CardContent>
      </Card>
    );
  }

  const deleteByKind = async (kind: GatewayApiTab, name: string, ns?: string) => {
    if (kind === 'httproutes') await k8sResourcesApi.deleteHTTPRoute(clusterId, ns ?? '', name);
    else if (kind === 'gateways') await k8sResourcesApi.deleteGateway(clusterId, ns ?? '', name);
    else if (kind === 'gatewayclasses') await k8sResourcesApi.deleteGatewayClass(clusterId, name);
    else if (kind === 'grpcroutes') await k8sResourcesApi.deleteGRPCRoute(clusterId, ns ?? '', name);
    else if (kind === 'tcproutes') await k8sResourcesApi.deleteTCPRoute(clusterId, ns ?? '', name);
    else if (kind === 'tlsroutes') await k8sResourcesApi.deleteTLSRoute(clusterId, ns ?? '', name);
    else if (kind === 'referencegrants') await k8sResourcesApi.deleteReferenceGrant(clusterId, ns ?? '', name);
    else await k8sResourcesApi.deleteBackendTLSPolicy(clusterId, ns ?? '', name);
  };

  const handleBatchDelete = async () => {
    if (!clusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const rowKey of Array.from(selectedKeys)) {
      const slash = rowKey.indexOf('/');
      const ns = !isClusterScoped && slash > 0 ? rowKey.slice(0, slash) : undefined;
      const name = !isClusterScoped && slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        await deleteByKind(tab, name, ns);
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

  const diagnoseGatewayResource = (kind: GatewayApiTab, name: string, ns?: string) => {
    if (!clusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId,
      namespace: ns,
      kind,
      kindLabel: KIND_LABELS[kind],
      name,
      lang: i18n.language,
    }));
  };

  const actionsCell = (kind: GatewayApiTab, name: string, ns?: string) => (
    <RowInspectDeleteActions
      compact inspectLabel={name} deleteLabel={t('k8sResources.actions.delete', { name })} canWrite={canWrite}
      onDiagnose={canUseAI && clusterId ? () => diagnoseGatewayResource(kind, name, ns) : undefined}
      extraActions={kind === 'httproutes' && ns ? [{
        key: 'topology',
        label: t('workloads.detail.tabTopology'),
        icon: <Network className="h-4 w-4 text-cyan-600 dark:text-cyan-400" />,
        onClick: () => setTopologyTarget({ namespace: ns, name }),
      }] : undefined}
      onInspect={() => setInspectTarget({ kind, name, namespace: ns })}
      onDelete={() => setDeleteTarget({ kind, name, namespace: ns })}
    />
  );

  // R1.4: use `namespace=` instead of `ns=` when jumping to Services
  const goService = (ns: string, name: string) =>
    navigate(`${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(ns)}&search=${encodeURIComponent(name)}`);

  const renderParentRefPills = (refs: GatewayParentRefInfo[]) => (
    <div className="flex min-w-0 flex-wrap gap-1">
      {refs.length > 0
        ? refs.slice(0, 2).map((p, i) => (
          <TruncatedBadge
            key={`${p.namespace}/${p.name}-${i}`}
            variant="outline"
            text={p.section_name ? `${p.name}:${p.section_name}` : p.name}
            className="font-mono text-[10px] font-normal"
          />
        ))
        : <span className="text-xs text-muted-foreground">—</span>}
    </div>
  );

  const renderBackendCell = (backends: HTTPRouteBackendInfo[], ns: string) => (
    <div className="flex min-w-0 flex-wrap gap-1">
      {backends.length > 0 ? backends.slice(0, 2).map((b, i) => {
        const lbl = `${b.name}${b.port ? `:${b.port}` : ''}${b.weight ? ` (${b.weight})` : ''}`;
        return b.kind === 'Service' || !b.kind ? (
          <button key={`${i}-${lbl}`} type="button" onClick={() => goService(b.namespace || ns, b.name)} className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] text-primary hover:bg-muted">
            {lbl}
          </button>
        ) : <TruncatedBadge key={`${i}-${lbl}`} variant="outline" text={lbl} className="font-mono text-[10px]" />;
      }) : <span className="text-xs text-muted-foreground">—</span>}
    </div>
  );

  const routeCols: K8sColumn<HTTPRouteItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[14%]', sortKey: 'name', render: (hr) => <TruncatedText text={hr.name} mono onClick={() => setInspectTarget({ kind: 'httproutes', name: hr.name, namespace: hr.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', render: (hr) => <TruncatedBadge variant="secondary" text={hr.namespace} className="font-mono text-[11px] font-normal" /> },
    { header: t('k8sResources.gatewayApi.columns.parentGateways'), headClassName: 'w-[14%]', render: (hr) => renderParentRefPills(hr.parent_refs) },
    {
      header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[14%]',
      render: (hr) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {hr.hostnames.length > 0 ? hr.hostnames.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">*</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.ingressColumns.rules'), headClassName: 'w-[19%]',
      render: (hr) => <HTTPRouteRulesCell rules={hr.rules} namespace={hr.namespace} onJumpService={goService} />,
    },
    { header: t('workloads.columns.status'), headClassName: 'w-[12%]', render: (hr) => <RouteStatusBadges accepted={hr.accepted} resolvedRefs={hr.resolved_refs} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[7%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (hr) => formatDateTime(hr.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (hr) => actionsCell('httproutes', hr.name, hr.namespace) },
  ];

  const gatewayCols: K8sColumn<GatewayItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[14%]', sortKey: 'name', render: (gw) => <TruncatedText text={gw.name} mono onClick={() => setInspectTarget({ kind: 'gateways', name: gw.name, namespace: gw.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', render: (gw) => <TruncatedBadge variant="secondary" text={gw.namespace} className="font-mono text-[11px] font-normal" /> },
    { header: t('k8sResources.gatewayApi.columns.gatewayClass'), headClassName: 'w-[11%]', sortKey: 'gateway_class_name', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (gw) => gw.gateway_class_name || '—' },
    {
      header: t('k8sResources.gatewayApi.columns.listeners'), headClassName: 'w-[18%]',
      render: (gw) => (
        <OverflowPillList
          items={gw.listeners} max={2} empty="" title={t('k8sResources.gatewayApi.columns.listeners')}
          renderItem={(l, i) => <TruncatedBadge key={`${l.name}-${i}`} variant="outline" text={`${l.name ? `${l.name}:` : ''}${l.protocol}:${l.port}${l.tls_mode ? ` (${l.tls_mode})` : ''}`} className="font-mono text-[10px] font-normal" />}
          renderPopoverItem={(l, i) => <Badge key={`${l.name}-${i}`} variant="secondary" className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal">{l.name}: {l.protocol}:{l.port}{l.hostname ? ` (${l.hostname})` : ''}{l.tls_mode ? ` · ${l.tls_mode}` : ''} · {l.attached_routes} routes</Badge>}
        />
      ),
    },
    {
      header: t('k8sResources.gatewayApi.columns.addresses'), headClassName: 'w-[12%]',
      render: (gw) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {gw.addresses.length > 0 ? gw.addresses.slice(0, 2).map((a) => <TruncatedBadge key={a} text={a} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    { header: t('k8sResources.gatewayApi.columns.routes'), headClassName: 'w-[7%]', sortKey: 'attached_routes', sortValue: (gw) => gw.attached_routes, cellClassName: 'font-mono text-xs', render: (gw) => gw.attached_routes },
    { header: t('workloads.columns.status'), headClassName: 'w-[9%]', render: (gw) => <StatusBadge status={gw.programmed ? 'ready' : gw.accepted ? 'updating' : 'pending'} dot label={t(gw.programmed ? 'k8sResources.gatewayApi.status.programmed' : gw.accepted ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[9%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (gw) => formatDateTime(gw.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (gw) => actionsCell('gateways', gw.name, gw.namespace) },
  ];

  const gcCols: K8sColumn<GatewayClassItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (gc) => <TruncatedText text={gc.name} mono onClick={() => setInspectTarget({ kind: 'gatewayclasses', name: gc.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('k8sResources.gatewayApi.columns.controller'), headClassName: 'w-[32%]', sortKey: 'controller_name', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (gc) => <span title={gc.controller_name}>{gc.controller_name || '—'}</span> },
    { header: t('k8sResources.gatewayApi.columns.description'), headClassName: 'w-[20%]', cellClassName: 'truncate text-xs text-muted-foreground', render: (gc) => <span title={gc.description}>{gc.description || '—'}</span> },
    { header: t('workloads.columns.status'), headClassName: 'w-[10%]', render: (gc) => <StatusBadge status={gc.accepted ? 'ready' : 'pending'} dot label={t(gc.accepted ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (gc) => formatDateTime(gc.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (gc) => actionsCell('gatewayclasses', gc.name) },
  ];

  const grpcCols: K8sColumn<GRPCRouteItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[15%]', sortKey: 'name', render: (r) => <TruncatedText text={r.name} mono onClick={() => setInspectTarget({ kind: 'grpcroutes', name: r.name, namespace: r.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', render: (r) => <TruncatedBadge variant="secondary" text={r.namespace} className="font-mono text-[11px]" /> },
    { header: t('k8sResources.gatewayApi.columns.parentGateways'), headClassName: 'w-[15%]', render: (r) => renderParentRefPills(r.parent_refs) },
    { header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[15%]', render: (r) => r.hostnames.length > 0 ? r.hostnames.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="mr-1 font-mono text-[10px]" />) : <span className="text-xs text-muted-foreground">*</span> },
    { header: t('k8sResources.ingressColumns.rules'), headClassName: 'w-[17%]', render: (r) => renderBackendCell(r.rules.flatMap((x) => x.backends), r.namespace) },
    { header: t('workloads.columns.status'), headClassName: 'w-[12%]', render: (r) => <RouteStatusBadges accepted={r.accepted} resolvedRefs={r.resolved_refs} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[6%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (r) => formatDateTime(r.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (r) => actionsCell('grpcroutes', r.name, r.namespace) },
  ];

  const tcpCols: K8sColumn<TCPRouteItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (r) => <TruncatedText text={r.name} mono onClick={() => setInspectTarget({ kind: 'tcproutes', name: r.name, namespace: r.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (r) => <TruncatedBadge variant="secondary" text={r.namespace} className="font-mono text-[11px]" /> },
    { header: t('k8sResources.gatewayApi.columns.parentGateways'), headClassName: 'w-[19%]', render: (r) => renderParentRefPills(r.parent_refs) },
    { header: t('k8sResources.gatewayApi.columns.backends', { defaultValue: 'Backends' }), headClassName: 'w-[22%]', render: (r) => renderBackendCell(r.backends, r.namespace) },
    { header: t('workloads.columns.status'), headClassName: 'w-[12%]', render: (r) => <RouteStatusBadges accepted={r.accepted} resolvedRefs={r.resolved_refs} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[8%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (r) => formatDateTime(r.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (r) => actionsCell('tcproutes', r.name, r.namespace) },
  ];

  const tlsCols: K8sColumn<TLSRouteItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[15%]', sortKey: 'name', render: (r) => <TruncatedText text={r.name} mono onClick={() => setInspectTarget({ kind: 'tlsroutes', name: r.name, namespace: r.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', render: (r) => <TruncatedBadge variant="secondary" text={r.namespace} className="font-mono text-[11px]" /> },
    { header: t('k8sResources.gatewayApi.columns.parentGateways'), headClassName: 'w-[15%]', render: (r) => renderParentRefPills(r.parent_refs) },
    { header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[15%]', render: (r) => r.hostnames.length > 0 ? r.hostnames.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="mr-1 font-mono text-[10px]" />) : <span className="text-xs text-muted-foreground">*</span> },
    { header: t('k8sResources.gatewayApi.columns.backends', { defaultValue: 'Backends' }), headClassName: 'w-[17%]', render: (r) => renderBackendCell(r.backends, r.namespace) },
    { header: t('workloads.columns.status'), headClassName: 'w-[12%]', render: (r) => <RouteStatusBadges accepted={r.accepted} resolvedRefs={r.resolved_refs} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[6%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (r) => formatDateTime(r.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (r) => actionsCell('tlsroutes', r.name, r.namespace) },
  ];

  const rgCols: K8sColumn<ReferenceGrantItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (r) => <TruncatedText text={r.name} mono onClick={() => setInspectTarget({ kind: 'referencegrants', name: r.name, namespace: r.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (r) => <TruncatedBadge variant="secondary" text={r.namespace} className="font-mono text-[11px]" /> },
    {
      header: t('k8sResources.gatewayApi.columns.from', { defaultValue: 'From' }), headClassName: 'w-[26%]',
      render: (r) => (
        <div className="flex flex-wrap gap-1">
          {r.from.map((f, i) => <TruncatedBadge key={i} variant="outline" text={`${f.kind} (${f.namespace})`} className="font-mono text-[10px]" />)}
        </div>
      ),
    },
    {
      header: t('k8sResources.gatewayApi.columns.to', { defaultValue: 'To' }), headClassName: 'w-[26%]',
      render: (r) => (
        <div className="flex flex-wrap gap-1">
          {r.to.map((toItem, i) => <TruncatedBadge key={i} variant="secondary" text={`${toItem.kind}${toItem.name ? `/${toItem.name}` : '/*'}`} className="font-mono text-[10px]" />)}
        </div>
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[9%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (r) => formatDateTime(r.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (r) => actionsCell('referencegrants', r.name, r.namespace) },
  ];

  const btpCols: K8sColumn<BackendTLSPolicyItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (b) => <TruncatedText text={b.name} mono onClick={() => setInspectTarget({ kind: 'backendtlspolicies', name: b.name, namespace: b.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (b) => <TruncatedBadge variant="secondary" text={b.namespace} className="font-mono text-[11px]" /> },
    {
      header: t('k8sResources.gatewayApi.columns.targetRefs', { defaultValue: 'Target Refs' }), headClassName: 'w-[21%]',
      render: (b) => <div className="flex flex-wrap gap-1">{b.target_refs.map((tr) => <TruncatedBadge key={tr} variant="outline" text={tr} className="font-mono text-[10px]" />)}</div>,
    },
    { header: t('k8sResources.gatewayApi.columns.hostname', { defaultValue: 'Hostname' }), headClassName: 'w-[19%]', cellClassName: 'font-mono text-xs', render: (b) => <TruncatedText text={b.hostname || '—'} mono /> },
    { header: t('workloads.columns.status'), headClassName: 'w-[12%]', render: (b) => <RouteStatusBadges accepted={b.accepted} resolvedRefs={b.resolved_refs} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[9%]', sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (b) => formatDateTime(b.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (b) => actionsCell('backendtlspolicies', b.name, b.namespace) },
  ];

  const emptyIcon = tab === 'gatewayclasses'
    ? <Layers3 className="h-6 w-6 text-muted-foreground" />
    : tab === 'referencegrants' || tab === 'backendtlspolicies'
      ? <Shield className="h-6 w-6 text-muted-foreground" />
      : tab === 'httproutes'
        ? <Globe className="h-6 w-6 text-muted-foreground" />
        : <Network className="h-6 w-6 text-muted-foreground" />;

  const renderDetailBody = (detail: GatewayAnyDetail, yamlEditor: ReactNode) => {
    if (!inspectTarget) return null;
    const kindLabel = KIND_LABELS[inspectTarget.kind];
    return (
      <GatewaySummaryWithEvents
        clusterId={clusterId}
        namespace={inspectTarget.namespace}
        kind={kindLabel}
        name={inspectTarget.name}
        yamlEditor={yamlEditor}
      >
        {inspectTarget.kind === 'gatewayclasses' && (() => {
          const d = detail as GatewayClassDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.controller')}</dt><dd className="mt-1 font-mono font-medium">{d.controller_name || '—'}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><StatusBadge status={d.accepted ? 'ready' : 'pending'} dot label={d.accepted ? t('k8sResources.gatewayApi.status.accepted') : t('k8sResources.gatewayApi.status.pending')} /></dd></div>
                <div><dt className="text-muted-foreground">API Version</dt><dd className="mt-1 font-mono">{d.api_version}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.createdAt')}</dt><dd className="mt-1">{formatDateTime(d.created_at)}</dd></div>
                {d.description && <div className="sm:col-span-2"><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.description')}</dt><dd className="mt-1">{d.description}</dd></div>}
                {(d.status_reason || d.status_message) && (
                  <div className="sm:col-span-2">
                    <dt className="text-muted-foreground">{t('k8sResources.gatewayApi.statusMessage', { defaultValue: 'Status Condition' })}</dt>
                    <dd className="mt-1 font-mono">{d.status_reason ? `${d.status_reason}: ` : ''}{d.status_message || '—'}</dd>
                  </div>
                )}
              </dl>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {inspectTarget.kind === 'gateways' && (() => {
          const d = detail as GatewayDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.gatewayClass')}</dt><dd className="mt-1 font-mono font-medium">{d.gateway_class_name || '—'}</dd></div>
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.routes')}</dt><dd className="mt-1 font-mono">{d.attached_routes}</dd></div>
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.addresses')}</dt><dd className="mt-1 font-mono">{d.addresses.length ? d.addresses.join(', ') : '—'}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1 flex gap-1.5"><StatusBadge status={d.accepted ? 'ready' : 'pending'} dot label="Accepted" /><StatusBadge status={d.programmed ? 'ready' : 'pending'} dot label="Programmed" /></dd></div>
                {(d.status_reason || d.status_message) && (
                  <div className="sm:col-span-2">
                    <dt className="text-muted-foreground">{t('k8sResources.gatewayApi.statusMessage', { defaultValue: 'Status Condition' })}</dt>
                    <dd className="mt-1 font-mono">{d.status_reason ? `${d.status_reason}: ` : ''}{d.status_message || '—'}</dd>
                  </div>
                )}
              </dl>
              <div className="space-y-2">
                <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.gatewayApi.columns.listeners')} ({d.listeners.length})</div>
                <div className="divide-y rounded-lg border text-xs">
                  {d.listeners.length === 0 ? <p className="p-3 text-center text-muted-foreground">—</p> : d.listeners.map((l, i) => (
                    <div key={`${l.name}-${i}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                      <div className="font-mono"><span className="font-semibold">{l.name || `listener-${i}`}</span> · {l.protocol}:{l.port}{l.hostname ? ` (${l.hostname})` : ''}</div>
                      <div className="flex items-center gap-2">
                        {l.tls_mode && <Badge variant="outline" className="font-mono text-[10px]">{l.tls_mode}</Badge>}
                        <Badge variant="secondary" className="font-mono text-[10px]">{l.attached_routes} routes</Badge>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {inspectTarget.kind === 'httproutes' && (() => {
          const d = detail as HTTPRouteDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                <div><dt className="text-muted-foreground">{t('k8sResources.ingressColumns.hosts')}</dt><dd className="mt-1 font-mono">{d.hostnames.length ? d.hostnames.join(', ') : '*'}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><RouteStatusBadges accepted={d.accepted} resolvedRefs={d.resolved_refs} /></dd></div>
              </dl>
              <div className="space-y-2">
                <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.gatewayApi.columns.parentGateways')}</div>
                <ParentRefsList parentRefs={d.parent_refs} />
              </div>
              <HTTPRouteRulesView rules={d.rules} namespace={d.namespace} onJumpService={goService} />
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {inspectTarget.kind === 'grpcroutes' && (() => {
          const d = detail as GRPCRouteDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                <div><dt className="text-muted-foreground">{t('k8sResources.ingressColumns.hosts')}</dt><dd className="mt-1 font-mono">{d.hostnames.length ? d.hostnames.join(', ') : '*'}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><RouteStatusBadges accepted={d.accepted} resolvedRefs={d.resolved_refs} /></dd></div>
              </dl>
              <ParentRefsList parentRefs={d.parent_refs} />
              <div className="space-y-2">
                {d.rules.map((r, i) => (
                  <div key={i} className="space-y-1.5 rounded-lg border p-3 text-xs">
                    <div className="font-mono font-semibold">{r.matches.join(' | ') || '*'}</div>
                    {r.headers && r.headers.length > 0 && <div className="font-mono text-[11px] text-muted-foreground">Headers: {r.headers.join(', ')}</div>}
                    {r.filters && r.filters.length > 0 && <div className="font-mono text-[11px] text-muted-foreground">Filters: {r.filters.join(', ')}</div>}
                    <BackendsList backends={r.backends} routeNamespace={d.namespace} onJumpService={goService} />
                  </div>
                ))}
              </div>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {(inspectTarget.kind === 'tcproutes' || inspectTarget.kind === 'tlsroutes') && (() => {
          const d = detail as TCPRouteDetail | TLSRouteDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                {'hostnames' in d && <div><dt className="text-muted-foreground">{t('k8sResources.ingressColumns.hosts')}</dt><dd className="mt-1 font-mono">{d.hostnames.length ? d.hostnames.join(', ') : '*'}</dd></div>}
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><RouteStatusBadges accepted={d.accepted} resolvedRefs={d.resolved_refs} /></dd></div>
              </dl>
              <ParentRefsList parentRefs={d.parent_refs} />
              <div className="space-y-1.5">
                <div className="text-xs font-semibold text-muted-foreground">{t('k8sResources.gatewayApi.columns.backends', { defaultValue: 'Backends' })}</div>
                <BackendsList backends={d.backends} routeNamespace={d.namespace} onJumpService={goService} />
              </div>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {inspectTarget.kind === 'referencegrants' && (() => {
          const d = detail as ReferenceGrantDetail;
          return (
            <div className="space-y-4">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1.5 rounded-lg border p-3 text-xs">
                  <div className="font-semibold text-muted-foreground">{t('k8sResources.gatewayApi.columns.from', { defaultValue: 'From' })}</div>
                  {d.from.map((f, i) => <div key={i} className="font-mono">{f.group}/{f.kind} ({f.namespace})</div>)}
                </div>
                <div className="space-y-1.5 rounded-lg border p-3 text-xs">
                  <div className="font-semibold text-muted-foreground">{t('k8sResources.gatewayApi.columns.to', { defaultValue: 'To' })}</div>
                  {d.to.map((x, i) => <div key={i} className="font-mono">{x.group}/{x.kind}{x.name ? `/${x.name}` : '/*'}</div>)}
                </div>
              </div>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}

        {inspectTarget.kind === 'backendtlspolicies' && (() => {
          const d = detail as BackendTLSPolicyDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.hostname', { defaultValue: 'Hostname' })}</dt><dd className="mt-1 font-mono font-medium">{d.hostname || '—'}</dd></div>
                <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><RouteStatusBadges accepted={d.accepted} resolvedRefs={d.resolved_refs} /></dd></div>
                <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.targetRefs', { defaultValue: 'Target Refs' })}</dt><dd className="mt-1 font-mono">{d.target_refs.join(', ') || '—'}</dd></div>
                <div><dt className="text-muted-foreground">WellKnownCACerts</dt><dd className="mt-1 font-mono">{d.well_known_ca_certs || d.ca_cert_refs?.join(', ') || '—'}</dd></div>
                {(d.status_reason || d.status_message) && (
                  <div className="sm:col-span-2">
                    <dt className="text-muted-foreground">{t('k8sResources.gatewayApi.statusMessage', { defaultValue: 'Status Condition' })}</dt>
                    <dd className="mt-1 font-mono">{d.status_reason ? `${d.status_reason}: ` : ''}{d.status_message || '—'}</dd>
                  </div>
                )}
              </dl>
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
            </div>
          );
        })()}
      </GatewaySummaryWithEvents>
    );
  };

  const applyByKind = (kind: GatewayApiTab, name: string, ns: string | undefined, nextYAML: string, dryRun?: boolean): Promise<GatewayAnyDetail> => {
    if (kind === 'httproutes') return k8sResourcesApi.applyHTTPRouteYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    if (kind === 'gateways') return k8sResourcesApi.applyGatewayYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    if (kind === 'gatewayclasses') return k8sResourcesApi.applyGatewayClassYAML(clusterId, name, nextYAML, dryRun);
    if (kind === 'grpcroutes') return k8sResourcesApi.applyGRPCRouteYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    if (kind === 'tcproutes') return k8sResourcesApi.applyTCPRouteYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    if (kind === 'tlsroutes') return k8sResourcesApi.applyTLSRouteYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    if (kind === 'referencegrants') return k8sResourcesApi.applyReferenceGrantYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
    return k8sResourcesApi.applyBackendTLSPolicyYAML(clusterId, ns ?? '', name, nextYAML, dryRun);
  };

  const loadByKind = (kind: GatewayApiTab, name: string, ns?: string): Promise<GatewayAnyDetail> => {
    if (kind === 'httproutes') return k8sResourcesApi.getHTTPRoute(clusterId, ns ?? '', name);
    if (kind === 'gateways') return k8sResourcesApi.getGateway(clusterId, ns ?? '', name);
    if (kind === 'gatewayclasses') return k8sResourcesApi.getGatewayClass(clusterId, name);
    if (kind === 'grpcroutes') return k8sResourcesApi.getGRPCRoute(clusterId, ns ?? '', name);
    if (kind === 'tcproutes') return k8sResourcesApi.getTCPRoute(clusterId, ns ?? '', name);
    if (kind === 'tlsroutes') return k8sResourcesApi.getTLSRoute(clusterId, ns ?? '', name);
    if (kind === 'referencegrants') return k8sResourcesApi.getReferenceGrant(clusterId, ns ?? '', name);
    return k8sResourcesApi.getBackendTLSPolicy(clusterId, ns ?? '', name);
  };

  const rowKeyFn = (it: GatewayAnyItem) => ('namespace' in it && it.namespace ? `${it.namespace}/${it.name}` : it.name);

  return (
    <>
      <ErrorNotice error={error} retry={() => void refetch()} />
      <Card className="overflow-hidden shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
          {!showTopologyView ? (
            <SearchInput
              value={search}
              onChange={(v) => { setSearch(v); setPage(1); }}
              placeholder={t(`k8sResources.gatewayApi.searchPlaceholder.${tab}`, { defaultValue: `Search ${KIND_LABELS[tab]}...` })}
            />
          ) : (
            <span className="text-xs font-medium text-muted-foreground">
              {t('k8sResources.gatewayApi.globalTopologyHint', { defaultValue: 'GatewayClass → Gateway → Route → Backend Service' })}
            </span>
          )}
          <div className="flex flex-wrap items-center gap-2">
            {supportsGlobalTopology && (
              <div className="inline-flex rounded-md border bg-muted/40 p-0.5 text-xs">
                <button
                  type="button"
                  onClick={() => setViewMode('list')}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded px-2 py-1 font-medium transition-colors ${!showTopologyView ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  <List className="h-3.5 w-3.5" />
                  {t('k8sResources.gatewayApi.viewList', { defaultValue: 'List' })}
                </button>
                <button
                  type="button"
                  onClick={() => setViewMode('topology')}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded px-2 py-1 font-medium transition-colors ${showTopologyView ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  <Network className="h-3.5 w-3.5" />
                  {t('k8sResources.gatewayApi.viewTopology', { defaultValue: 'Topology' })}
                </button>
              </div>
            )}
            {capabilities && apiVersion && (
              <Badge variant="outline" className="font-mono text-[11px] font-normal text-muted-foreground">
                gateway.networking.k8s.io/{apiVersion}
              </Badge>
            )}
          </div>
        </div>

        {showTopologyView ? (
          <GatewayGlobalTopologyView clusterId={clusterId} namespace={namespace} refreshNonce={refreshNonce} />
        ) : (
        <>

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

        {tab === 'httproutes' && <K8sDataTable columns={routeCols} items={items as HTTPRouteItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'gateways' && <K8sDataTable columns={gatewayCols} items={items as GatewayItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'gatewayclasses' && <K8sDataTable columns={gcCols} items={items as GatewayClassItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'grpcroutes' && <K8sDataTable columns={grpcCols} items={items as GRPCRouteItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1060px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'tcproutes' && <K8sDataTable columns={tcpCols} items={items as TCPRouteItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'tlsroutes' && <K8sDataTable columns={tlsCols} items={items as TLSRouteItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1040px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'referencegrants' && <K8sDataTable columns={rgCols} items={items as ReferenceGrantItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
        {tab === 'backendtlspolicies' && <K8sDataTable columns={btpCols} items={items as BackendTLSPolicyItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1000px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}

        <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} />
        </>
        )}
      </Card>

      <YamlDetailSheet<GatewayAnyDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${clusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget ? `${KIND_LABELS[inspectTarget.kind]} / ${inspectTarget.name}` : ''}
        description={inspectTarget?.namespace ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectTarget?.name}
        canWrite={canWrite}
        renderInspectActions={inspectTarget?.kind === 'httproutes' && inspectTarget.namespace ? (detail) => (
          <QuickActionButton
            tone="cyan"
            onClick={() => setTopologyTarget({
              namespace: inspectTarget.namespace!,
              name: inspectTarget.name,
              detail: detail as HTTPRouteDetail | null,
            })}
          >
            <Network className="mr-1.5 h-3.5 w-3.5" />
            {t('workloads.detail.tabTopology')}
          </QuickActionButton>
        ) : undefined}
        onDiagnose={canUseAI && clusterId && inspectTarget ? () => diagnoseGatewayResource(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace) : undefined}
        load={() => loadByKind(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', inspectTarget?.namespace)}
        save={(nextYAML) => applyByKind(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', inspectTarget?.namespace, nextYAML)}
        onDryRun={canWrite && inspectTarget ? async (nextYAML) => {
          await applyByKind(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace, nextYAML, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderBody={renderDetailBody}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      <HTTPRouteTopologyDialog
        open={Boolean(topologyTarget)}
        clusterId={clusterId}
        namespace={topologyTarget?.namespace ?? ''}
        name={topologyTarget?.name ?? ''}
        initialDetail={topologyTarget?.detail}
        onClose={() => setTopologyTarget(null)}
        onJumpService={goService}
      />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget) return;
          setDeleting(true);
          try {
            await deleteByKind(deleteTarget.kind, deleteTarget.name, deleteTarget.namespace);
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
    </>
  );
}
