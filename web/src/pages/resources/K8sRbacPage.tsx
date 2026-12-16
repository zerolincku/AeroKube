import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FileCode2, KeyRound, ShieldCheck, Sparkles, Trash2, UserCheck } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type K8sRoleBindingDetail, type K8sRoleBindingItem,
  type K8sRoleDetail, type K8sRoleItem,
  type ServiceAccountDetail, type ServiceAccountItem,
} from '@/api/modules/k8sResources';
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
import {
  AutoRefreshControl, BatchActionBar, ClusterOnlySelector, ConfirmDeleteDialog,
  K8sAnnotationsSection, K8sDataTable, K8sLabelsSection, OverflowPillList, RowInspectDeleteActions,
  SearchInput, YamlDetailSheet, type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

type K8sRbacTab = 'serviceaccounts' | 'roles' | 'clusterroles' | 'rolebindings' | 'clusterrolebindings';

const RBAC_TABS: { id: K8sRbacTab; label: string; clusterScoped: boolean }[] = [
  { id: 'serviceaccounts', label: 'ServiceAccount', clusterScoped: false },
  { id: 'roles', label: 'Role', clusterScoped: false },
  { id: 'clusterroles', label: 'ClusterRole', clusterScoped: true },
  { id: 'rolebindings', label: 'RoleBinding', clusterScoped: false },
  { id: 'clusterrolebindings', label: 'ClusterRoleBinding', clusterScoped: true },
];

type RbacAnyItem = ServiceAccountItem | K8sRoleItem | K8sRoleBindingItem;
type RbacAnyDetail = ServiceAccountDetail | K8sRoleDetail | K8sRoleBindingDetail;

const RBAC_KIND_LABELS: Record<K8sRbacTab, string> = {
  serviceaccounts: 'ServiceAccount',
  roles: 'Role',
  clusterroles: 'ClusterRole',
  rolebindings: 'RoleBinding',
  clusterrolebindings: 'ClusterRoleBinding',
};

export function K8sRbacPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [tab, setTab] = useState<K8sRbacTab>('serviceaccounts');
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const pageScopeKey = `${selectedClusterId}:${selectedNamespace}:${tab}`;
  const [pageState, setPageState] = useState({ scopeKey: pageScopeKey, page: 1 });
  const page = pageState.scopeKey === pageScopeKey ? pageState.page : 1;
  const setPage = useCallback(
    (next: number) => setPageState({ scopeKey: pageScopeKey, page: next }),
    [pageScopeKey],
  );
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${selectedNamespace}:${tab}:${debouncedSearch}:${page}`;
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

  const [inspectTarget, setInspectTarget] = useState<{ kind: K8sRbacTab; name: string; namespace?: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ kind: K8sRbacTab; name: string; namespace?: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);

  const isClusterScoped = tab === 'clusterroles' || tab === 'clusterrolebindings';

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || (!isClusterScoped && !selectedNamespace)) {
      return { tab, items: [] as RbacAnyItem[], total: 0 };
    }
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (tab === 'serviceaccounts') return { tab, ...(await k8sResourcesApi.listServiceAccounts(selectedClusterId, selectedNamespace, q)) };
    if (tab === 'roles') return { tab, ...(await k8sResourcesApi.listK8sRoles(selectedClusterId, selectedNamespace, q)) };
    if (tab === 'clusterroles') return { tab, ...(await k8sResourcesApi.listK8sClusterRoles(selectedClusterId, q)) };
    if (tab === 'rolebindings') return { tab, ...(await k8sResourcesApi.listK8sRoleBindings(selectedClusterId, selectedNamespace, q)) };
    return { tab, ...(await k8sResourcesApi.listK8sClusterRoleBindings(selectedClusterId, q)) };
  }, [selectedClusterId, selectedNamespace, isClusterScoped, tab, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `k8s-rbac:${selectedClusterId}:${isClusterScoped ? 'cluster' : selectedNamespace}:${tab}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const items = data?.tab === tab ? data.items : [];
  const total = data?.tab === tab ? data.total : 0;

  const deleteByKind = async (kind: K8sRbacTab, name: string, ns?: string) => {
    if (kind === 'serviceaccounts') await k8sResourcesApi.deleteServiceAccount(selectedClusterId, ns ?? '', name);
    else if (kind === 'roles') await k8sResourcesApi.deleteK8sRole(selectedClusterId, ns ?? '', name);
    else if (kind === 'clusterroles') await k8sResourcesApi.deleteK8sClusterRole(selectedClusterId, name);
    else if (kind === 'rolebindings') await k8sResourcesApi.deleteK8sRoleBinding(selectedClusterId, ns ?? '', name);
    else await k8sResourcesApi.deleteK8sClusterRoleBinding(selectedClusterId, name);
  };

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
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

  const diagnoseRbacResource = (kind: K8sRbacTab, name: string, ns?: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace: ns,
      kind,
      kindLabel: RBAC_KIND_LABELS[kind],
      name,
      lang: i18n.language,
    }));
  };

  const actionsCell = (kind: K8sRbacTab, name: string, ns?: string) => (
    <RowInspectDeleteActions
      inspectLabel={name}
      deleteLabel={t('k8sResources.actions.delete', { name })}
      canWrite={canWrite}
      onDiagnose={canUseAI && selectedClusterId ? () => diagnoseRbacResource(kind, name, ns) : undefined}
      onInspect={() => setInspectTarget({ kind, name, namespace: ns })}
      onDelete={() => setDeleteTarget({ kind, name, namespace: ns })}
    />
  );

  const saCols: K8sColumn<ServiceAccountItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[19%]', sortKey: 'name', render: (sa) => <TruncatedText text={sa.name} mono onClick={() => setInspectTarget({ kind: 'serviceaccounts', name: sa.name, namespace: sa.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[13%]', sortKey: 'namespace', render: (sa) => <TruncatedBadge variant="secondary" text={sa.namespace} className="font-mono text-[11px]" /> },
    { header: t('k8sRbac.columns.secretsCount', { defaultValue: 'Secrets' }), headClassName: 'w-[9%]', sortKey: 'secrets_count', sortValue: (sa) => sa.secrets_count, cellClassName: 'font-mono text-xs', render: (sa) => sa.secrets_count },
    {
      header: t('k8sRbac.columns.imagePullSecrets', { defaultValue: 'ImagePullSecrets' }), headClassName: 'w-[23%]',
      render: (sa) => (
        <OverflowPillList
          items={sa.image_pull_secrets} max={2} title="ImagePullSecrets"
          renderItem={(s) => <TruncatedBadge key={s} variant="outline" text={s} className="font-mono text-[10px]" />}
        />
      ),
    },
    { header: t('k8sRbac.columns.automount', { defaultValue: 'Automount Token' }), headClassName: 'w-[12%]', render: (sa) => <Badge variant={sa.automount_token === false ? 'outline' : 'secondary'} className="text-[10px]">{sa.automount_token === false ? t('rbac.audit.no') : t('rbac.audit.yes')}</Badge> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[13%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (sa) => formatDateTime(sa.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (sa) => actionsCell('serviceaccounts', sa.name, sa.namespace) },
  ];

  const roleCols = (clusterScoped: boolean): K8sColumn<K8sRoleItem>[] => [
    { header: t('workloads.columns.name'), headClassName: clusterScoped ? 'w-[42%]' : 'w-[30%]', sortKey: 'name', render: (r) => <TruncatedText text={r.name} mono onClick={() => setInspectTarget({ kind: clusterScoped ? 'clusterroles' : 'roles', name: r.name, namespace: r.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    ...(!clusterScoped ? [{ header: t('workloads.columns.namespace'), headClassName: 'w-[18%]', sortKey: 'namespace', render: (r: K8sRoleItem) => <TruncatedBadge variant="secondary" text={r.namespace || '—'} className="font-mono text-[11px]" /> }] : []),
    { header: t('k8sRbac.columns.rulesCount', { defaultValue: 'Policy Rules' }), headClassName: 'w-[16%]', sortKey: 'rules_count', sortValue: (r) => r.rules_count, cellClassName: 'font-mono text-xs', render: (r) => r.rules_count },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[20%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (r) => formatDateTime(r.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[13%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (r) => actionsCell(clusterScoped ? 'clusterroles' : 'roles', r.name, r.namespace) },
  ];

  const bindingCols = (clusterScoped: boolean): K8sColumn<K8sRoleBindingItem>[] => [
    { header: t('workloads.columns.name'), headClassName: clusterScoped ? 'w-[24%]' : 'w-[19%]', sortKey: 'name', render: (b) => <TruncatedText text={b.name} mono onClick={() => setInspectTarget({ kind: clusterScoped ? 'clusterrolebindings' : 'rolebindings', name: b.name, namespace: b.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    ...(!clusterScoped ? [{ header: t('workloads.columns.namespace'), headClassName: 'w-[13%]', sortKey: 'namespace', render: (b: K8sRoleBindingItem) => <TruncatedBadge variant="secondary" text={b.namespace || '—'} className="font-mono text-[11px]" /> }] : []),
    { header: t('k8sRbac.columns.roleRef', { defaultValue: 'Role Ref' }), headClassName: 'w-[21%]', sortKey: 'role_ref_name', render: (b) => <Badge variant="outline" className="font-mono text-[11px]">{b.role_ref_kind}/{b.role_ref_name}</Badge> },
    {
      header: t('k8sRbac.columns.subjects', { defaultValue: 'Subjects' }), headClassName: 'w-[24%]',
      render: (b) => (
        <OverflowPillList
          items={b.subjects} max={2} title={t('k8sRbac.columns.subjects', { defaultValue: 'Subjects' })}
          renderItem={(s, i) => <TruncatedBadge key={i} variant="secondary" text={`${s.kind}:${s.namespace ? `${s.namespace}/` : ''}${s.name}`} className="font-mono text-[10px]" />}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[12%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (b) => formatDateTime(b.created_at) },
    { header: t('workloads.columns.actions'), headClassName: `${clusterScoped ? 'w-[12%]' : 'w-[11%]'} pr-4 text-right`, cellClassName: 'pr-4 text-right', render: (b) => actionsCell(clusterScoped ? 'clusterrolebindings' : 'rolebindings', b.name, b.namespace) },
  ];

  const loadDetail = (kind: K8sRbacTab, name: string, ns?: string): Promise<RbacAnyDetail> => {
    if (kind === 'serviceaccounts') return k8sResourcesApi.getServiceAccount(selectedClusterId, ns ?? '', name);
    if (kind === 'roles') return k8sResourcesApi.getK8sRole(selectedClusterId, ns ?? '', name);
    if (kind === 'clusterroles') return k8sResourcesApi.getK8sClusterRole(selectedClusterId, name);
    if (kind === 'rolebindings') return k8sResourcesApi.getK8sRoleBinding(selectedClusterId, ns ?? '', name);
    return k8sResourcesApi.getK8sClusterRoleBinding(selectedClusterId, name);
  };

  const applyDetail = (kind: K8sRbacTab, name: string, ns: string | undefined, nextYaml: string, dryRun?: boolean): Promise<RbacAnyDetail> => {
    if (kind === 'serviceaccounts') return k8sResourcesApi.applyServiceAccountYAML(selectedClusterId, ns ?? '', name, nextYaml, dryRun);
    if (kind === 'roles') return k8sResourcesApi.applyK8sRoleYAML(selectedClusterId, ns ?? '', name, nextYaml, dryRun);
    if (kind === 'clusterroles') return k8sResourcesApi.applyK8sClusterRoleYAML(selectedClusterId, name, nextYaml, dryRun);
    if (kind === 'rolebindings') return k8sResourcesApi.applyK8sRoleBindingYAML(selectedClusterId, ns ?? '', name, nextYaml, dryRun);
    return k8sResourcesApi.applyK8sClusterRoleBindingYAML(selectedClusterId, name, nextYaml, dryRun);
  };

  const renderSummary = (detail: RbacAnyDetail) => {
    if (!inspectTarget) return null;
    if (inspectTarget.kind === 'serviceaccounts') {
      const sa = detail as ServiceAccountDetail;
      return (
        <div className="space-y-4">
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
            <div><dt className="text-muted-foreground">{t('k8sRbac.columns.automount', { defaultValue: 'Automount Token' })}</dt><dd className="mt-1 font-mono">{sa.automount_token === false ? t('rbac.audit.no') : t('rbac.audit.yes')}</dd></div>
            <div><dt className="text-muted-foreground">Secrets</dt><dd className="mt-1 font-mono">{sa.secret_names?.join(', ') || '—'}</dd></div>
            <div><dt className="text-muted-foreground">ImagePullSecrets</dt><dd className="mt-1 font-mono">{sa.image_pull_secrets.join(', ') || '—'}</dd></div>
          </dl>
          <K8sLabelsSection title={t('namespaces.columns.labels')} map={sa.labels} />
          <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={sa.annotations} />
        </div>
      );
    }
    if (inspectTarget.kind === 'roles' || inspectTarget.kind === 'clusterroles') {
      const r = detail as K8sRoleDetail;
      return (
        <div className="space-y-4">
          {r.aggregation_labels && r.aggregation_labels.length > 0 && (
            <div className="text-xs">
              <span className="font-semibold text-muted-foreground">Aggregation Rule: </span>
              <span className="font-mono">{r.aggregation_labels.join(', ')}</span>
            </div>
          )}
          <div className="space-y-1.5">
            <div className="text-xs font-semibold text-muted-foreground">Policy Rules ({r.rules.length})</div>
            <div className="divide-y rounded-lg border text-xs">
              {r.rules.length === 0 ? <p className="p-3 text-center text-muted-foreground">—</p> : r.rules.map((rule, idx) => (
                <div key={idx} className="space-y-1 px-3 py-2 font-mono">
                  <div><span className="text-muted-foreground">apiGroups:</span> {rule.api_groups.map((g) => g || '""').join(', ') || '—'}</div>
                  <div><span className="text-muted-foreground">resources:</span> {rule.resources.join(', ') || rule.non_resource_urls?.join(', ') || '—'}</div>
                  {rule.resource_names && rule.resource_names.length > 0 && (
                    <div><span className="text-muted-foreground">resourceNames:</span> {rule.resource_names.join(', ')}</div>
                  )}
                  <div className="flex flex-wrap gap-1 pt-0.5">
                    {rule.verbs.map((v) => <Badge key={v} variant="secondary" className="text-[10px]">{v}</Badge>)}
                  </div>
                </div>
              ))}
            </div>
          </div>
          <K8sLabelsSection title={t('namespaces.columns.labels')} map={r.labels} />
          <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={r.annotations} />
        </div>
      );
    }
    const b = detail as K8sRoleBindingDetail;
    return (
      <div className="space-y-4">
        <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
          <div><dt className="text-muted-foreground">{t('k8sRbac.columns.roleRef', { defaultValue: 'Role Ref' })}</dt><dd className="mt-1 font-mono font-medium">{b.role_ref_kind}/{b.role_ref_name}</dd></div>
          <div><dt className="text-muted-foreground">{t('k8sRbac.columns.subjects', { defaultValue: 'Subjects' })}</dt><dd className="mt-1 font-mono">{b.subjects_count}</dd></div>
        </dl>
        <div className="divide-y rounded-lg border text-xs">
          {b.subjects.length === 0 ? <p className="p-3 text-center text-muted-foreground">—</p> : b.subjects.map((sub, i) => (
            <div key={i} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 font-mono">
              <span><Badge variant="outline" className="mr-2 text-[10px]">{sub.kind}</Badge>{sub.name}</span>
              <span className="text-muted-foreground">{sub.namespace || 'cluster'}</span>
            </div>
          ))}
        </div>
        <K8sLabelsSection title={t('namespaces.columns.labels')} map={b.labels} />
        <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={b.annotations} />
      </div>
    );
  };

  const rowKeyFn = (it: RbacAnyItem) => ('namespace' in it && it.namespace ? `${it.namespace}/${it.name}` : it.name);
  const emptyIcon = tab === 'serviceaccounts'
    ? <UserCheck className="h-6 w-6 text-muted-foreground" />
    : tab.includes('binding')
      ? <KeyRound className="h-6 w-6 text-muted-foreground" />
      : <ShieldCheck className="h-6 w-6 text-muted-foreground" />;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('k8sRbac.title', { defaultValue: 'Kubernetes RBAC' })}
        description={t('k8sRbac.subtitle', { defaultValue: 'Manage ServiceAccounts, Roles, ClusterRoles, RoleBindings, and ClusterRoleBindings on the cluster.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            {isClusterScoped ? (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
                ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
              />
            ) : (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
              />
            )}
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

      {clusters.length > 0 && (
        <div className="inline-flex flex-wrap items-center rounded-lg border bg-muted/40 p-1">
          {RBAC_TABS.map((tItem) => (
            <button
              key={tItem.id}
              type="button"
              onClick={() => setTab(tItem.id)}
              className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${tab === tItem.id ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
            >
              {tItem.label}
            </button>
          ))}
        </div>
      )}

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('k8sRbac.searchPlaceholder', { defaultValue: 'Search RBAC resource name or role ref...' })} />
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

          {tab === 'serviceaccounts' && <K8sDataTable columns={saCols} items={items as ServiceAccountItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'roles' && <K8sDataTable columns={roleCols(false)} items={items as K8sRoleItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[820px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'clusterroles' && <K8sDataTable columns={roleCols(true)} items={items as K8sRoleItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[800px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'rolebindings' && <K8sDataTable columns={bindingCols(false)} items={items as K8sRoleBindingItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'clusterrolebindings' && <K8sDataTable columns={bindingCols(true)} items={items as K8sRoleBindingItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[900px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<RbacAnyDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${selectedClusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget?.name ?? ''}
        description={inspectTarget?.namespace ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectTarget ? `${inspectTarget.kind}/${inspectTarget.name}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseRbacResource(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace) : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() => loadDetail(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', inspectTarget?.namespace)}
        save={(nextYaml) => applyDetail(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', inspectTarget?.namespace, nextYaml)}
        onDryRun={canWrite && inspectTarget ? async (nextYaml) => {
          await applyDetail(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={renderSummary}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />
      <ResourceCreateWizardDialog open={wizardOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} namespaces={namespaces.map((ns) => ns.name)} initialKind="ServiceAccount" onOpenChange={setWizardOpen} onCreated={() => void refetch()} />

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
    </div>
  );
}
