import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { FileCode2, Globe, Network, Shield, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type EndpointSliceDetail, type EndpointSliceItem,
  type IngressClassDetail, type IngressClassItem,
  type NetworkPolicyDetail, type NetworkPolicyItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { ROUTE_PATHS } from '@/config/paths';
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
import {
  AutoRefreshControl, BatchActionBar, ClusterOnlySelector, ConfirmDeleteDialog,
  K8sAnnotationsSection, K8sDataTable, K8sLabelsSection, RowInspectDeleteActions, SearchInput,
  YamlDetailSheet, type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

// ---- NetworkPolicy List Page ----

export function NetworkPolicyListPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${selectedNamespace}:${debouncedSearch}:${page}`;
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

  const [inspectTarget, setInspectTarget] = useState<{ namespace: string; name: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ namespace: string; name: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as NetworkPolicyItem[], total: 0 };
    return k8sResourcesApi.listNetworkPolicies(selectedClusterId, selectedNamespace, {
      page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort),
    });
  }, [selectedClusterId, selectedNamespace, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `netpol:${selectedClusterId}:${selectedNamespace}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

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
        await k8sResourcesApi.deleteNetworkPolicy(selectedClusterId, ns, name);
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

  const diagnoseNetPol = (namespace: string, name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind: 'networkpolicies',
      kindLabel: 'NetworkPolicy',
      name,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<NetworkPolicyItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[18%]', sortKey: 'name', render: (np) => <TruncatedText text={np.name} mono onClick={() => setInspectTarget({ namespace: np.namespace, name: np.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', sortKey: 'namespace', render: (np) => <TruncatedBadge variant="secondary" text={np.namespace} className="font-mono text-[11px]" /> },
    { header: t('k8sResources.serviceColumns.selector'), headClassName: 'w-[21%]', cellClassName: 'font-mono text-xs text-muted-foreground', render: (np) => <TruncatedText text={np.pod_selector || '*'} mono /> },
    { header: t('netSec.netpol.policyTypes', { defaultValue: 'Policy Types' }), headClassName: 'w-[15%]', render: (np) => <div className="flex flex-wrap gap-1">{np.policy_types.map((pt) => <Badge key={pt} variant="outline" className="text-[10px]">{pt}</Badge>)}</div> },
    { header: t('netSec.netpol.rules', { defaultValue: 'Ingress / Egress' }), headClassName: 'w-[12%]', cellClassName: 'font-mono text-xs', render: (np) => `${np.ingress_rules_count} / ${np.egress_rules_count}` },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (np) => formatDateTime(np.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (np) => <RowInspectDeleteActions inspectLabel={np.name} deleteLabel={t('k8sResources.actions.delete', { name: np.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseNetPol(np.namespace, np.name) : undefined} onInspect={() => setInspectTarget({ namespace: np.namespace, name: np.name })} onDelete={() => setDeleteTarget({ namespace: np.namespace, name: np.name })} /> },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('netSec.netpol.title', { defaultValue: 'NetworkPolicies' })}
        description={t('netSec.netpol.subtitle', { defaultValue: 'Control L3/L4 Pod ingress and egress traffic isolation rules per namespace.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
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

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('netSec.netpol.searchPlaceholder', { defaultValue: 'Search NetworkPolicy name or podSelector...' })} />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          <K8sDataTable columns={cols} items={items} rowKey={(np) => `${np.namespace}/${np.name}`} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[980px] table-fixed" emptyIcon={<Shield className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<NetworkPolicyDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `netpol:${selectedClusterId}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
        title={`NetworkPolicy / ${inspectTarget?.name ?? ''}`}
        description={inspectTarget ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : ''}
        resourceLabel={inspectTarget ? `networkpolicy/${inspectTarget.name}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseNetPol(inspectTarget.namespace, inspectTarget.name) : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() => k8sResourcesApi.getNetworkPolicy(selectedClusterId, inspectTarget?.namespace ?? '', inspectTarget?.name ?? '')}
        save={(nextYaml) => k8sResourcesApi.applyNetworkPolicyYAML(selectedClusterId, inspectTarget?.namespace ?? '', inspectTarget?.name ?? '', nextYaml)}
        onDryRun={canWrite && inspectTarget ? async (nextYaml) => {
          await k8sResourcesApi.applyNetworkPolicyYAML(selectedClusterId, inspectTarget.namespace, inspectTarget.name, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(np) => (
          <div className="space-y-4">
            <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
              <div><dt className="text-muted-foreground">{t('k8sResources.serviceColumns.selector')}</dt><dd className="mt-1 font-mono">{np.pod_selector || '*'}</dd></div>
              <div><dt className="text-muted-foreground">{t('netSec.netpol.policyTypes', { defaultValue: 'Policy Types' })}</dt><dd className="mt-1 font-mono">{np.policy_types.join(', ') || '—'}</dd></div>
            </dl>
            {(['ingress', 'egress'] as const).map((dir) => {
              const rules = dir === 'ingress' ? np.ingress_rules : np.egress_rules;
              return (
                <div key={dir} className="space-y-1.5">
                  <div className="text-xs font-semibold text-muted-foreground capitalize">{dir} Rules ({rules?.length ?? 0})</div>
                  {!rules?.length ? <p className="rounded-lg border py-3 text-center text-xs text-muted-foreground">—</p> : (
                    <div className="divide-y rounded-lg border text-xs">
                      {rules.map((r, i) => (
                        <div key={i} className="space-y-1 px-3 py-2 font-mono">
                          <div><span className="text-muted-foreground">Ports:</span> {r.ports.join(', ') || 'All'}</div>
                          <div><span className="text-muted-foreground">Peers:</span> {r.peers.join(' | ') || 'All'}</div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              );
            })}
            <K8sLabelsSection title={t('namespaces.columns.labels')} map={np.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={np.annotations} />
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />
      <ResourceCreateWizardDialog open={wizardOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} namespaces={namespaces.map((ns) => ns.name)} initialKind="NetworkPolicy" onOpenChange={setWizardOpen} onCreated={() => void refetch()} />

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
            await k8sResourcesApi.deleteNetworkPolicy(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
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

// ---- IngressClass List Page ----

export function IngressClassListPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const { clusters, clustersLoaded, selectedClusterId, setClusterId } = useClusterNamespaceContext({ loadNamespaces: false });

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${debouncedSearch}:${page}`;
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

  const [inspectName, setInspectName] = useState<string | null>(null);
  const [deleteName, setDeleteName] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId) return { items: [] as IngressClassItem[], total: 0 };
    return k8sResourcesApi.listIngressClasses(selectedClusterId, { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) });
  }, [selectedClusterId, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `ingressclasses:${selectedClusterId}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const name of Array.from(selectedKeys)) {
      try {
        await k8sResourcesApi.deleteIngressClass(selectedClusterId, name);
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

  const diagnoseIngressClass = (name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      kind: 'ingressclasses',
      kindLabel: 'IngressClass',
      name,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<IngressClassItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[22%]', sortKey: 'name',
      render: (ic) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={ic.name} mono onClick={() => setInspectName(ic.name)} className="font-medium hover:text-primary hover:underline" />
          {ic.is_default && <Badge variant="secondary" className="shrink-0 text-[10px]">{t('k8sResources.scDefault')}</Badge>}
        </div>
      ),
    },
    { header: t('k8sResources.gatewayApi.columns.controller'), headClassName: 'w-[32%]', sortKey: 'controller', cellClassName: 'font-mono text-xs text-muted-foreground', render: (ic) => <TruncatedText text={ic.controller} mono /> },
    { header: t('netSec.ingressClass.parameters', { defaultValue: 'Parameters' }), headClassName: 'w-[20%]', cellClassName: 'font-mono text-xs', render: (ic) => ic.parameters_name ? `${ic.parameters_kind || ''}/${ic.parameters_name}` : '—' },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[14%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (ic) => formatDateTime(ic.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[12%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (ic) => <RowInspectDeleteActions inspectLabel={ic.name} deleteLabel={t('k8sResources.actions.delete', { name: ic.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseIngressClass(ic.name) : undefined} onInspect={() => setInspectName(ic.name)} onDelete={() => setDeleteName(ic.name)} /> },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('netSec.ingressClass.title', { defaultValue: 'IngressClasses' })}
        description={t('netSec.ingressClass.subtitle', { defaultValue: 'Inspect cluster IngressClass controllers, default class status, and controller parameter references.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterOnlySelector
              clusters={clusters} selectedClusterId={selectedClusterId}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
              ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
            />
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('netSec.ingressClass.searchPlaceholder', { defaultValue: 'Search IngressClass name or controller...' })} />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          <K8sDataTable columns={cols} items={items} rowKey={(ic) => ic.name} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[900px] table-fixed" emptyIcon={<Globe className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<IngressClassDetail>
        open={Boolean(inspectName)}
        loadKey={inspectName ? `ic:${selectedClusterId}:${inspectName}` : ''}
        title={`IngressClass / ${inspectName ?? ''}`}
        description={t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectName ? `ingressclass/${inspectName}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectName ? () => diagnoseIngressClass(inspectName) : undefined}
        successMessage={inspectName ? t('workloads.detail.yamlApplied', { name: inspectName }) : undefined}
        load={() => k8sResourcesApi.getIngressClass(selectedClusterId, inspectName ?? '')}
        save={(nextYaml) => k8sResourcesApi.applyIngressClassYAML(selectedClusterId, inspectName ?? '', nextYaml)}
        onDryRun={canWrite && inspectName ? async (nextYaml) => {
          await k8sResourcesApi.applyIngressClassYAML(selectedClusterId, inspectName, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(ic) => (
          <div className="space-y-4">
            <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
              <div><dt className="text-muted-foreground">{t('k8sResources.gatewayApi.columns.controller')}</dt><dd className="mt-1 font-mono font-medium">{ic.controller}</dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.scDefault')}</dt><dd className="mt-1">{ic.is_default ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              <div className="sm:col-span-2"><dt className="text-muted-foreground">{t('netSec.ingressClass.parameters', { defaultValue: 'Parameters' })}</dt><dd className="mt-1 font-mono">{ic.parameters_name ? `${ic.parameters_kind || ''}/${ic.parameters_name}${ic.parameters_namespace ? ` (${ic.parameters_namespace})` : ''}` : '—'}</dd></div>
            </dl>
            <K8sLabelsSection title={t('namespaces.columns.labels')} map={ic.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={ic.annotations} />
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectName(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />

      <ConfirmDeleteDialog
        open={Boolean(deleteName)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteName ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteName(null)}
        onConfirm={async () => {
          if (!deleteName || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deleteIngressClass(selectedClusterId, deleteName);
            toast.success(t('k8sResources.toast.deleted', { name: deleteName }));
            setDeleteName(null);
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

// ---- EndpointSlice Read-Only Page ----

export function EndpointSliceListPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [inspectTarget, setInspectTarget] = useState<{ namespace: string; name: string } | null>(null);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as EndpointSliceItem[], total: 0 };
    return k8sResourcesApi.listEndpointSlices(selectedClusterId, selectedNamespace, {
      page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort),
    });
  }, [selectedClusterId, selectedNamespace, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `endpointslices:${selectedClusterId}:${selectedNamespace}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const diagnoseEndpointSlice = (namespace: string, name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind: 'endpointslices',
      kindLabel: 'EndpointSlice',
      name,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<EndpointSliceItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[20%]', sortKey: 'name', render: (es) => <TruncatedText text={es.name} mono onClick={() => setInspectTarget({ namespace: es.namespace, name: es.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', sortKey: 'namespace', render: (es) => <TruncatedBadge variant="secondary" text={es.namespace} className="font-mono text-[11px]" /> },
    {
      header: t('netSec.endpointSlice.service', { defaultValue: 'Service' }), headClassName: 'w-[16%]', sortKey: 'service_name',
      render: (es) => es.service_name ? (
        <button
          type="button"
          onClick={() => navigate(`${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(es.namespace)}&search=${encodeURIComponent(es.service_name)}`)}
          className="max-w-full truncate font-mono text-xs text-primary hover:underline"
        >
          {es.service_name}
        </button>
      ) : <span className="text-xs text-muted-foreground">—</span>,
    },
    { header: t('netSec.endpointSlice.addressType', { defaultValue: 'Address Type' }), headClassName: 'w-[10%]', render: (es) => <Badge variant="outline" className="font-mono text-[10px]">{es.address_type}</Badge> },
    { header: t('k8sResources.serviceColumns.ports'), headClassName: 'w-[17%]', render: (es) => <div className="flex flex-wrap gap-1">{es.ports.map((p) => <Badge key={p} variant="secondary" className="font-mono text-[10px]">{p}</Badge>)}</div> },
    { header: t('netSec.endpointSlice.readyCount', { defaultValue: 'Ready / Total' }), headClassName: 'w-[10%]', sortKey: 'ready_count', sortValue: (es) => es.ready_count, cellClassName: 'font-mono text-xs', render: (es) => `${es.ready_count} / ${es.endpoints_count}` },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[7%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (es) => formatDateTime(es.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[8%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (es) => (
        <RowInspectDeleteActions
          inspectLabel={es.name}
          deleteLabel=""
          canWrite={false}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnoseEndpointSlice(es.namespace, es.name) : undefined}
          onInspect={() => setInspectTarget({ namespace: es.namespace, name: es.name })}
          onDelete={() => {}}
        />
      ),
    },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('netSec.endpointSlice.title', { defaultValue: 'EndpointSlices' })}
        description={t('netSec.endpointSlice.subtitle', { defaultValue: 'Read-only view of discovery.k8s.io/v1 EndpointSlices, endpoint readiness conditions, ports, and Pod targets.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
            />
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('netSec.endpointSlice.searchPlaceholder', { defaultValue: 'Search EndpointSlice, Service, or address type...' })} />
          </div>

          <K8sDataTable columns={cols} items={items} rowKey={(es) => `${es.namespace}/${es.name}`} loading={loading} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1040px] table-fixed" emptyIcon={<Network className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<EndpointSliceDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `es:${selectedClusterId}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
        title={`EndpointSlice / ${inspectTarget?.name ?? ''}`}
        description={inspectTarget ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : ''}
        resourceLabel={inspectTarget ? `endpointslice/${inspectTarget.name}` : undefined}
        canWrite={false}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseEndpointSlice(inspectTarget.namespace, inspectTarget.name) : undefined}
        load={() => k8sResourcesApi.getEndpointSlice(selectedClusterId, inspectTarget?.namespace ?? '', inspectTarget?.name ?? '')}
        save={async () => { throw new Error('Read-only resource'); }}
        renderSummary={(es) => (
          <div className="space-y-4">
            <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
              <div><dt className="text-muted-foreground">{t('netSec.endpointSlice.service', { defaultValue: 'Service' })}</dt><dd className="mt-1 font-mono font-medium">{es.service_name || '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('netSec.endpointSlice.addressType', { defaultValue: 'Address Type' })}</dt><dd className="mt-1 font-mono">{es.address_type}</dd></div>
              <div><dt className="text-muted-foreground">{t('netSec.endpointSlice.readyCount', { defaultValue: 'Ready / Total' })}</dt><dd className="mt-1 font-mono">{es.ready_count} / {es.endpoints_count}</dd></div>
            </dl>
            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-muted-foreground">Endpoints ({es.endpoints.length})</div>
              <div className="divide-y rounded-lg border text-xs">
                {es.endpoints.length === 0 ? <p className="p-3 text-center text-muted-foreground">—</p> : es.endpoints.map((ep, idx) => (
                  <div key={idx} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <div className="space-y-0.5 font-mono">
                      <div className="font-semibold">{ep.addresses.join(', ')}</div>
                      <div className="text-[11px] text-muted-foreground">
                        {ep.target_kind && ep.target_name ? `${ep.target_kind}/${ep.target_name}` : ''}
                        {ep.node_name ? ` · ${ep.node_name}` : ''}
                        {ep.zone ? ` · ${ep.zone}` : ''}
                      </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <StatusBadge status={ep.ready ? 'ready' : 'notready'} dot label={ep.ready ? 'Ready' : 'NotReady'} />
                      {ep.serving && <Badge variant="outline" className="text-[10px]">Serving</Badge>}
                      {ep.terminating && <Badge variant="destructive" className="text-[10px]">Terminating</Badge>}
                    </div>
                  </div>
                ))}
              </div>
            </div>
            <K8sLabelsSection title={t('namespaces.columns.labels')} map={es.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={es.annotations} />
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
      />
    </div>
  );
}
