import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { FileCode2, LockKeyhole, Network, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ConfigMapItem, type SecretItem, type ServiceItem } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ResourceDetailSheet, type InspectResourceTarget } from '@/components/resource-actions/ResourceDetailSheets';
import {
  AutoRefreshControl, BatchActionBar, ConfirmDeleteDialog, K8sDataTable,
  OverflowPillList, RowInspectDeleteActions, SearchInput, SelectFilter,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

type ResourceKindTab = 'services' | 'configmaps' | 'secrets';

const WIZARD_KIND = { services: 'Service', configmaps: 'ConfigMap', secrets: 'Secret' } as const;
const DETAIL_TITLE_KEY = { services: 'k8sResources.detail.serviceTitle', configmaps: 'k8sResources.detail.configMapTitle', secrets: 'k8sResources.detail.secretTitle' } as const;
const INSPECT_KIND = { services: 'service', configmaps: 'configmap', secrets: 'secret' } as const;

const SERVICE_TYPES = ['ClusterIP', 'NodePort', 'LoadBalancer', 'ExternalName'] as const;
const SECRET_TYPES = [
  'Opaque',
  'kubernetes.io/tls',
  'kubernetes.io/dockerconfigjson',
  'kubernetes.io/service-account-token',
] as const;

function ResourcePageView({ resourceType }: { resourceType: ResourceKindTab }) {
  const { t, i18n } = useTranslation();
  const [searchParams] = useSearchParams();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canRevealSecret = can(identity, 'resources.secrets.read');
  const canWrite = can(identity, resourceType === 'secrets' ? 'resources.secrets.write' : 'resources.write');
  const canUseAI = can(identity, 'ai.use');

  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const urlSearch = searchParams.get('search') ?? '';
  const [prevUrlSearch, setPrevUrlSearch] = useState(urlSearch);
  const [prevResourceType, setPrevResourceType] = useState(resourceType);
  const [search, setSearch] = useState(urlSearch);
  const debouncedSearch = useDebouncedValue(search, 250);
  const [typeFilter, setTypeFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${selectedNamespace}:${resourceType}:${debouncedSearch}:${typeFilter}:${page}`;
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

  const [inspectTarget, setInspectTarget] = useState<InspectResourceTarget | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<InspectResourceTarget | null>(null);
  const [deleting, setDeleting] = useState(false);

  // R1.4: Sync URL search param into search state when navigating from Gateway / Ingress / other pages
  if (urlSearch !== prevUrlSearch) {
    setPrevUrlSearch(urlSearch);
    setSearch(urlSearch);
    setPage(1);
  }

  // Reset type filter when switching resource tabs
  if (resourceType !== prevResourceType) {
    setPrevResourceType(resourceType);
    setTypeFilter('all');
    setPage(1);
  }

  const fetchResources = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as (ServiceItem | ConfigMapItem | SecretItem)[], total: 0 };
    const statusParam = resourceType !== 'configmaps' && typeFilter !== 'all' ? typeFilter : undefined;
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, status: statusParam, ...toSortParams(sort) };
    if (resourceType === 'services') return k8sResourcesApi.listServices(selectedClusterId, selectedNamespace, q);
    if (resourceType === 'configmaps') return k8sResourcesApi.listConfigMaps(selectedClusterId, selectedNamespace, q);
    return k8sResourcesApi.listSecrets(selectedClusterId, selectedNamespace, q);
  }, [selectedClusterId, selectedNamespace, resourceType, page, pageSize, debouncedSearch, typeFilter, sort]);

  const { data, loading, error, refetch: loadData, mutate } = useFetchData(fetchResources, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${resourceType}:${page}:${pageSize}:${debouncedSearch}:${typeFilter}:${sortRequestKey(sort)}`,
  });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const kind = INSPECT_KIND[resourceType];

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const rowKey of Array.from(selectedKeys)) {
      const slash = rowKey.indexOf('/');
      const ns = slash > 0 ? rowKey.slice(0, slash) : selectedNamespace;
      const name = slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        if (resourceType === 'services') await k8sResourcesApi.deleteService(selectedClusterId, ns, name);
        else if (resourceType === 'configmaps') await k8sResourcesApi.deleteConfigMap(selectedClusterId, ns, name);
        else await k8sResourcesApi.deleteSecret(selectedClusterId, ns, name);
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
    void loadData();
  };

  const nameCell = (item: { name: string; namespace: string }) => (
    <TruncatedText text={item.name} mono onClick={() => setInspectTarget({ kind, name: item.name, namespace: item.namespace })} className="font-medium hover:text-primary hover:underline" />
  );
  const nsCell = (item: { namespace: string }) => <TruncatedBadge variant="secondary" text={item.namespace} className="font-mono text-[11px] font-normal" />;
  const actionsCell = (item: { name: string; namespace: string }) => (
    <RowInspectDeleteActions
      inspectLabel={t(DETAIL_TITLE_KEY[resourceType], { name: item.name })}
      deleteLabel={t('k8sResources.actions.delete', { name: item.name })}
      canWrite={canWrite}
      onDiagnose={canUseAI && selectedClusterId ? () => launchAiPrompt(buildResourceDiagnoseLaunch({
        clusterId: selectedClusterId,
        namespace: item.namespace,
        kind: resourceType,
        kindLabel: WIZARD_KIND[resourceType],
        name: item.name,
        lang: i18n.language,
      })) : undefined}
      onInspect={() => setInspectTarget({ kind, name: item.name, namespace: item.namespace })}
      onDelete={() => setDeleteTarget({ kind, name: item.name, namespace: item.namespace })}
    />
  );
  const keysCell = (keys: string[], max: number) => (
    <OverflowPillList
      items={keys} max={max} title="Keys"
      renderItem={(k) => <TruncatedBadge key={k} text={k} className="font-mono text-[10px] font-normal" />}
      renderPopoverItem={(k) => <Badge key={k} variant="secondary" className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal">{k}</Badge>}
    />
  );

  const svcCols: K8sColumn<ServiceItem>[] = [
    { header: t('k8sResources.serviceColumns.name'), headClassName: 'w-[14%]', sortKey: 'name', render: nameCell },
    { header: t('k8sResources.serviceColumns.namespace'), headClassName: 'w-[10%]', sortKey: 'namespace', render: nsCell },
    { header: t('k8sResources.serviceColumns.type'), headClassName: 'w-[9%]', sortKey: 'type', render: (s) => <Badge variant="outline" className="font-mono text-[11px]">{s.type || 'ClusterIP'}</Badge> },
    { header: t('k8sResources.serviceColumns.clusterIP'), headClassName: 'w-[11%]', sortKey: 'cluster_ip', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (s) => s.cluster_ip || 'None' },
    {
      header: t('k8sResources.detail.externalIps', { defaultValue: 'External IPs' }), headClassName: 'w-[11%]',
      render: (s) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {s.external_ips?.length > 0
            ? s.external_ips.slice(0, 2).map((ip) => <TruncatedBadge key={ip} variant="outline" text={ip} className="font-mono text-[10px]" />)
            : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.serviceColumns.ports'), headClassName: 'w-[17%]',
      render: (s) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {s.ports.length > 0
            ? s.ports.map((p, i) => (
              <TruncatedBadge
                key={`${p.name ?? ''}-${p.port}-${i}`}
                variant="secondary"
                text={`${p.name ? `${p.name}: ` : ''}${p.port}:${p.target_port}/${p.protocol}${p.node_port ? ` (${p.node_port})` : ''}`}
                className="font-mono text-[10px]"
              />
            ))
            : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    { header: t('k8sResources.serviceColumns.selector'), headClassName: 'w-[10%]', cellClassName: 'text-xs text-muted-foreground', render: (s) => <TruncatedText mono text={Object.entries(s.selector || {}).map(([k, v]) => `${k}=${v}`).join(', ') || '—'} /> },
    { header: t('k8sResources.serviceColumns.createdAt'), headClassName: 'w-[8%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (s) => formatDateTime(s.created_at) },
    { header: t('k8sResources.serviceColumns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const cmCols: K8sColumn<ConfigMapItem>[] = [
    { header: t('k8sResources.configColumns.name'), headClassName: 'w-[21%]', sortKey: 'name', render: nameCell },
    { header: t('k8sResources.configColumns.namespace'), headClassName: 'w-[13%]', sortKey: 'namespace', render: nsCell },
    { header: t('k8sResources.configColumns.keys'), headClassName: 'w-[35%]', render: (cm) => keysCell([...(cm.keys ?? []), ...(cm.binary_keys ?? []).map((k) => `${k} (bin)`)], 4) },
    { header: t('k8sResources.configColumns.count'), headClassName: 'w-[8%]', sortKey: 'data_count', sortValue: (cm) => cm.data_count, cellClassName: 'font-mono text-xs', render: (cm) => cm.data_count },
    { header: t('k8sResources.configColumns.createdAt'), headClassName: 'w-[12%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (cm) => formatDateTime(cm.created_at) },
    { header: t('k8sResources.configColumns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const secCols: K8sColumn<SecretItem>[] = [
    { header: t('k8sResources.secretColumns.name'), headClassName: 'w-[18%]', sortKey: 'name', render: nameCell },
    { header: t('k8sResources.secretColumns.namespace'), headClassName: 'w-[12%]', sortKey: 'namespace', render: nsCell },
    { header: t('k8sResources.secretColumns.type'), headClassName: 'w-[17%]', sortKey: 'type', cellClassName: 'text-xs text-muted-foreground', render: (s) => <TruncatedText text={s.type} mono /> },
    { header: t('k8sResources.secretColumns.keys'), headClassName: 'w-[23%]', render: (s) => keysCell(s.keys, 3) },
    { header: t('k8sResources.secretColumns.count'), headClassName: 'w-[7%]', sortKey: 'data_count', sortValue: (s) => s.data_count, cellClassName: 'font-mono text-xs', render: (s) => s.data_count },
    { header: t('k8sResources.secretColumns.createdAt'), headClassName: 'w-[12%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (s) => formatDateTime(s.created_at) },
    { header: t('k8sResources.secretColumns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const emptyIcon = resourceType === 'services' ? <Network className="h-6 w-6 text-muted-foreground" /> : resourceType === 'configmaps' ? <FileCode2 className="h-6 w-6 text-muted-foreground" /> : <LockKeyhole className="h-6 w-6 text-muted-foreground" />;

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`k8sResources.pages.${resourceType}.title`)} description={t(`k8sResources.pages.${resourceType}.subtitle`)}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void loadData()} disabled={!selectedClusterId} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void loadData()} refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
                <Button size="sm" variant="outline" onClick={() => setApplyOpen(true)}>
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

      <ErrorNotice error={error} retry={() => void loadData()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t(`k8sResources.pages.${resourceType}.searchPlaceholder`)} />
            {resourceType === 'services' && (
              <SelectFilter
                value={typeFilter}
                onChange={(v) => { setTypeFilter(v); setPage(1); }}
                ariaLabel={t('k8sResources.serviceColumns.type')}
                width="w-44"
                options={[
                  { value: 'all', label: t('k8sResources.allTypes', { defaultValue: 'All Types' }) },
                  ...SERVICE_TYPES.map((tp) => ({ value: tp, label: tp })),
                ]}
              />
            )}
            {resourceType === 'secrets' && (
              <SelectFilter
                value={typeFilter}
                onChange={(v) => { setTypeFilter(v); setPage(1); }}
                ariaLabel={t('k8sResources.secretColumns.type')}
                width="w-60"
                options={[
                  { value: 'all', label: t('k8sResources.allTypes', { defaultValue: 'All Types' }) },
                  ...SECRET_TYPES.map((tp) => ({ value: tp, label: tp })),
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

          {resourceType === 'services' ? (
            <K8sDataTable
              columns={svcCols}
              items={items as ServiceItem[]}
              rowKey={(i) => `${i.namespace}/${i.name}`}
              loading={loading}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              minWidth="min-w-[1160px] table-fixed"
              emptyIcon={emptyIcon}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          ) : resourceType === 'configmaps' ? (
            <K8sDataTable
              columns={cmCols}
              items={items as ConfigMapItem[]}
              rowKey={(i) => `${i.namespace}/${i.name}`}
              loading={loading}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              minWidth="min-w-[1000px] table-fixed"
              emptyIcon={emptyIcon}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          ) : (
            <K8sDataTable
              columns={secCols}
              items={items as SecretItem[]}
              rowKey={(i) => `${i.namespace}/${i.name}`}
              loading={loading}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              minWidth="min-w-[1040px] table-fixed"
              emptyIcon={emptyIcon}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          )}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <ResourceDetailSheet open={Boolean(inspectTarget)} clusterId={selectedClusterId} target={inspectTarget} canRevealSecret={canRevealSecret} onOpenChange={(o) => { if (!o) setInspectTarget(null); }} onUpdated={() => void loadData()} />
      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void loadData()} />
      <ResourceCreateWizardDialog open={wizardOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} namespaces={namespaces.map((ns) => ns.name)} initialKind={WIZARD_KIND[resourceType]} onOpenChange={setWizardOpen} onCreated={() => void loadData()} />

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
            if (deleteTarget.kind === 'service') await k8sResourcesApi.deleteService(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            else if (deleteTarget.kind === 'configmap') await k8sResourcesApi.deleteConfigMap(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            else await k8sResourcesApi.deleteSecret(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const next = prev.items.filter((i) => !(i.namespace === deleteTarget.namespace && i.name === deleteTarget.name));
              return { ...prev, items: next, total: Math.max(0, prev.total - (prev.items.length - next.length)) };
            });
            toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void loadData();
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

export function ServiceListPage() { return <ResourcePageView resourceType="services" />; }
export function ConfigMapListPage() { return <ResourcePageView resourceType="configmaps" />; }
export function SecretListPage() { return <ResourcePageView resourceType="secrets" />; }
