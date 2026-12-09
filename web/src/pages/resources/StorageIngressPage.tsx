import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { FileCode2, Globe, HardDriveDownload, Layers3, Lock, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type GatewayAPICapabilities, type IngressDetail, type IngressItem,
  type PVCDetail, type PVCItem, type StorageClassDetail, type StorageClassItem,
} from '@/api/modules/k8sResources';
import { GatewayApiPanel, type GatewayApiTab } from './GatewayApiPanel';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  ClusterOnlySelector, ConfirmDeleteDialog, K8sDataTable, OverflowPillList,
  RowInspectDeleteActions, SearchInput, SelectFilter, YamlDetailSheet, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

type ExtendedKind = 'ingresses' | 'pvcs' | 'storageclasses';
interface InspectTarget { kind: ExtendedKind; name: string; namespace?: string; }

const ROUTING_TABS = [
  { id: 'ingresses', label: 'Ingress' },
  { id: 'httproutes', label: 'HTTPRoute' },
  { id: 'gateways', label: 'Gateway' },
  { id: 'gatewayclasses', label: 'GatewayClass' },
] as const;

function StorageIngressView({ resourceType }: { resourceType: ExtendedKind }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const canWrite = can(useStore((s) => s.identity), 'resources.write');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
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
    const q = { page, page_size: pageSize, search: search.trim() || undefined };
    if (resourceType === 'ingresses') return k8sResourcesApi.listIngresses(selectedClusterId, selectedNamespace, q);
    if (resourceType === 'pvcs') {
      return k8sResourcesApi.listPVCs(selectedClusterId, selectedNamespace, { ...q, status: statusFilter === 'all' ? undefined : statusFilter });
    }
    return k8sResourcesApi.listStorageClasses(selectedClusterId, q);
  }, [isGatewayTab, selectedClusterId, selectedNamespace, isClusterScoped, resourceType, page, pageSize, search, statusFilter]);

  const { data, loading, error, refetch, mutate } = useFetchData(fetcher, {
    requestKey: `${selectedClusterId}:${isClusterScoped ? 'cluster' : selectedNamespace}:${resourceType}:${isGatewayTab ? 'gw' : 'std'}:${page}:${pageSize}:${search}:${statusFilter}`,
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

  const nsCell = (ns: string) => <TruncatedBadge variant="secondary" text={ns} className="font-mono text-[11px] font-normal" />;
  const actionsCell = (kind: ExtendedKind, name: string, namespace?: string) => (
    <RowInspectDeleteActions
      inspectLabel={name}
      deleteLabel={t('k8sResources.actions.delete', { name })}
      canWrite={canWrite}
      onInspect={() => setInspectTarget({ kind, name, namespace })}
      onDelete={() => setDeleteTarget({ kind, name, namespace })}
    />
  );

  const goService = (ns: string) => navigate(`${ROUTE_PATHS.SERVICES}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ns)}`);

  const ingressCols: K8sColumn<IngressItem>[] = [
    {
      header: t('k8sResources.ingressColumns.name'), headClassName: 'w-[17%]',
      render: (ing) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={ing.name} mono onClick={() => setInspectTarget({ kind: 'ingresses', name: ing.name, namespace: ing.namespace })} className="font-medium hover:text-primary hover:underline" />
          {ing.tls && <Badge variant="secondary" className="shrink-0 gap-0.5 px-1.5 text-[10px]"><Lock className="h-2.5 w-2.5" />TLS</Badge>}
        </div>
      ),
    },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', render: (ing) => nsCell(ing.namespace) },
    { header: t('k8sResources.ingressColumns.class'), headClassName: 'w-[11%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (ing) => ing.ingress_class || '—' },
    {
      header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[19%]',
      render: (ing) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {ing.hosts.length > 0 ? ing.hosts.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">*</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.ingressColumns.rules'), headClassName: 'w-[22%]',
      render: (ing) => (
        <OverflowPillList
          items={ing.rules} max={2} empty="" title={t('k8sResources.ingressColumns.rules')} popoverWidth="w-96" layout="col"
          renderItem={(r, i) => (
            <button key={`${r.service_name}-${i}`} type="button" onClick={() => goService(ing.namespace)} className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] hover:border-primary hover:text-primary">
              {r.path || '/'} → {r.service_name}:{r.service_port}
            </button>
          )}
          renderPopoverItem={(r, i) => (
            <button key={`${r.service_name}-${i}`} type="button" onClick={() => goService(ing.namespace)} className="w-full cursor-pointer break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] hover:border-primary hover:text-primary">
              {r.path || '/'} → {r.service_name}:{r.service_port}
            </button>
          )}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (ing) => formatDateTime(ing.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (ing) => actionsCell('ingresses', ing.name, ing.namespace) },
  ];

  const pvcCols: K8sColumn<PVCItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[17%]', render: (p) => <TruncatedText text={p.name} mono onClick={() => setInspectTarget({ kind: 'pvcs', name: p.name, namespace: p.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', render: (p) => nsCell(p.namespace) },
    { header: t('workloads.columns.status'), headClassName: 'w-[10%]', render: (p) => <StatusBadge status={p.status === 'Bound' ? 'ready' : p.status === 'Lost' ? 'failed' : 'pending'} dot label={t(`k8sResources.pvcStatus.${p.status.toLowerCase()}`, { defaultValue: p.status })} /> },
    { header: t('k8sResources.pvcColumns.capacity'), headClassName: 'w-[9%]', cellClassName: 'font-mono text-xs font-medium', render: (p) => p.capacity || '—' },
    { header: t('k8sResources.pvcColumns.accessModes'), headClassName: 'w-[10%]', render: (p) => <div className="flex flex-wrap gap-1">{p.access_modes.map((m) => <Badge key={m} variant="outline" className="font-mono text-[10px]">{m}</Badge>)}</div> },
    { header: t('k8sResources.pvcColumns.storageClass'), headClassName: 'w-[13%]', cellClassName: 'text-xs text-muted-foreground', render: (p) => <TruncatedText text={p.storage_class || '—'} mono /> },
    {
      header: t('k8sResources.pvcColumns.mountedBy'), headClassName: 'w-[12%]',
      render: (p) => (
        <OverflowPillList
          items={p.mounted_by} max={1} title={t('k8sResources.pvcColumns.mountedBy')}
          renderItem={(pod) => <TruncatedBadge key={pod} text={pod} className="font-mono text-[10px] font-normal" />}
          renderPopoverItem={(pod) => <Badge key={pod} variant="secondary" className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal">{pod}</Badge>}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (p) => formatDateTime(p.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (p) => actionsCell('pvcs', p.name, p.namespace) },
  ];

  const scCols: K8sColumn<StorageClassItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[22%]',
      render: (sc) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={sc.name} mono onClick={() => setInspectTarget({ kind: 'storageclasses', name: sc.name })} className="font-medium hover:text-primary hover:underline" />
          {sc.is_default && <Badge variant="secondary" className="shrink-0 text-[10px]">{t('k8sResources.scDefault')}</Badge>}
        </div>
      ),
    },
    { header: t('k8sResources.scColumns.provisioner'), headClassName: 'w-[26%]', cellClassName: 'text-xs text-muted-foreground', render: (sc) => <TruncatedText text={sc.provisioner} mono /> },
    { header: t('k8sResources.scColumns.reclaimPolicy'), headClassName: 'w-[12%]', cellClassName: 'font-mono text-xs', render: (sc) => sc.reclaim_policy },
    { header: t('k8sResources.scColumns.bindingMode'), headClassName: 'w-[16%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (sc) => sc.volume_binding_mode },
    { header: t('k8sResources.scColumns.expansion'), headClassName: 'w-[8%]', cellClassName: 'text-xs', render: (sc) => <Badge variant={sc.allow_volume_expansion ? 'secondary' : 'outline'} className="text-[10px]">{sc.allow_volume_expansion ? t('rbac.audit.yes') : t('rbac.audit.no')}</Badge> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (sc) => formatDateTime(sc.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (sc) => actionsCell('storageclasses', sc.name) },
  ];

  const emptyIcon = resourceType === 'ingresses' ? <Globe className="h-6 w-6 text-muted-foreground" /> : resourceType === 'pvcs' ? <HardDriveDownload className="h-6 w-6 text-muted-foreground" /> : <Layers3 className="h-6 w-6 text-muted-foreground" />;

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`k8sResources.pages.${resourceType}.title`)} description={t(`k8sResources.pages.${resourceType}.subtitle`)}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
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
                {resourceType === 'ingresses' && (
                  <Button size="sm" onClick={() => setWizardOpen(true)}>
                    <Sparkles className="mr-1.5 h-4 w-4" />{t('k8sResources.wizard.button')}
                  </Button>
                )}
              </>
            )}
          </div>
        )}
      </PageHeader>

      {resourceType === 'ingresses' && clusters.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex items-center rounded-lg border bg-muted/40 p-1">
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
        <Card className="overflow-hidden">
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
                ]}
              />
            )}
          </div>

          {resourceType === 'ingresses' ? (
            <K8sDataTable columns={ingressCols} items={items as IngressItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : resourceType === 'pvcs' ? (
            <K8sDataTable columns={pvcCols} items={items as PVCItem[]} rowKey={(p) => `${p.namespace}/${p.name}`} loading={loading} minWidth="min-w-[1140px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : (
            <K8sDataTable columns={scCols} items={items as StorageClassItem[]} rowKey={(s) => s.name} loading={loading} minWidth="min-w-[800px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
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
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() =>
          inspectTarget!.kind === 'ingresses'
            ? k8sResourcesApi.getIngress(selectedClusterId, inspectTarget!.namespace ?? '', inspectTarget!.name)
            : inspectTarget!.kind === 'pvcs'
            ? k8sResourcesApi.getPVC(selectedClusterId, inspectTarget!.namespace ?? '', inspectTarget!.name)
            : k8sResourcesApi.getStorageClass(selectedClusterId, inspectTarget!.name)
        }
        save={(nextYaml) =>
          inspectTarget!.kind === 'ingresses'
            ? k8sResourcesApi.applyIngressYAML(selectedClusterId, inspectTarget!.namespace ?? '', inspectTarget!.name, nextYaml)
            : inspectTarget!.kind === 'pvcs'
            ? k8sResourcesApi.applyPVCYAML(selectedClusterId, inspectTarget!.namespace ?? '', inspectTarget!.name, nextYaml)
            : k8sResourcesApi.applyStorageClassYAML(selectedClusterId, inspectTarget!.name, nextYaml)
        }
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={handleRefresh} />
      <ResourceCreateWizardDialog open={wizardOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} namespaces={namespaces.map((ns) => ns.name)} initialKind="Ingress" onOpenChange={setWizardOpen} onCreated={() => void refetch()} />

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
    </div>
  );
}

export function IngressListPage() { return <StorageIngressView resourceType="ingresses" />; }
export function PVCListPage() { return <StorageIngressView resourceType="pvcs" />; }
export function StorageClassListPage() { return <StorageIngressView resourceType="storageclasses" />; }
