import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, History, Package, RotateCcw, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type HelmReleaseDetail, type HelmReleaseItem, type HelmReleaseRevisionItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildHelmReleaseDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { LineNumberedYamlEditor } from '@/components/resource-actions/YamlEditorWithDiff';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useCloseOnAiOpen } from '@/hooks/use-close-on-ai-open';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, ConfirmDeleteDialog, K8sDataTable, QuickActionButton, RowInspectDeleteActions,
  SearchInput, SelectFilter, type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

const HELM_STATUSES = ['deployed', 'failed', 'superseded', 'uninstalled', 'pending-install', 'pending-upgrade', 'pending-rollback'] as const;

function helmStatusVariant(status: string): string {
  const s = status.toLowerCase();
  if (s === 'deployed') return 'ready';
  if (s === 'failed') return 'failed';
  if (s.startsWith('pending')) return 'pending';
  return 'neutral';
}

export function HelmReleasesPage() {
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
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');

  const [inspectTarget, setInspectTarget] = useState<{ namespace: string; name: string } | null>(null);
  useCloseOnAiOpen(Boolean(inspectTarget), () => setInspectTarget(null));
  const [detail, setDetail] = useState<HelmReleaseDetail | null>(null);
  const [history, setHistory] = useState<HelmReleaseRevisionItem[]>([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [valuesMode, setValuesMode] = useState<'user' | 'defaults'>('user');

  const [rollbackRev, setRollbackRev] = useState<number | null>(null);
  const [rollingBack, setRollingBack] = useState(false);
  const [uninstallTarget, setUninstallTarget] = useState<{ namespace: string; name: string } | null>(null);
  const [uninstalling, setUninstalling] = useState(false);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as HelmReleaseItem[], total: 0 };
    return k8sResourcesApi.listHelmReleases(selectedClusterId, selectedNamespace, {
      page,
      page_size: pageSize,
      search: debouncedSearch.trim() || undefined,
      status: statusFilter === 'all' ? undefined : statusFilter,
      ...toSortParams(sort),
    });
  }, [selectedClusterId, selectedNamespace, page, pageSize, debouncedSearch, statusFilter, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `helm:${selectedClusterId}:${selectedNamespace}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${sortRequestKey(sort)}`,
  });

  const loadDetail = useCallback(async (ns: string, name: string) => {
    if (!selectedClusterId) return;
    setDetailLoading(true);
    setDetailError(null);
    setValuesMode('user');
    try {
      const [rel, hist] = await Promise.all([
        k8sResourcesApi.getHelmRelease(selectedClusterId, ns, name),
        k8sResourcesApi.getHelmReleaseHistory(selectedClusterId, ns, name),
      ]);
      setDetail(rel);
      setHistory(hist);
    } catch (err) {
      setDetailError(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setDetailLoading(false);
    }
  }, [selectedClusterId, t]);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      if (!inspectTarget) {
        setDetail(null);
        setHistory([]);
        setDetailError(null);
        return;
      }
      void loadDetail(inspectTarget.namespace, inspectTarget.name);
    });
    return () => { active = false; };
  }, [inspectTarget, loadDetail]);

  const handleRollback = async () => {
    if (!selectedClusterId || !inspectTarget || rollbackRev === null) return;
    setRollingBack(true);
    try {
      const updated = await k8sResourcesApi.rollbackHelmRelease(selectedClusterId, inspectTarget.namespace, inspectTarget.name, { revision: rollbackRev });
      toast.success(t('helm.toast.rolledBack', { defaultValue: 'Rolled back "{{name}}" to revision #{{rev}}', name: inspectTarget.name, rev: rollbackRev }));
      setDetail(updated);
      setRollbackRev(null);
      void loadDetail(inspectTarget.namespace, inspectTarget.name);
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setRollingBack(false);
    }
  };

  const handleUninstall = async () => {
    if (!selectedClusterId || !uninstallTarget) return;
    setUninstalling(true);
    try {
      await k8sResourcesApi.uninstallHelmRelease(selectedClusterId, uninstallTarget.namespace, uninstallTarget.name);
      toast.success(t('helm.toast.uninstalled', { defaultValue: 'Uninstalled Helm release "{{name}}"', name: uninstallTarget.name }));
      if (inspectTarget?.name === uninstallTarget.name && inspectTarget.namespace === uninstallTarget.namespace) {
        setInspectTarget(null);
      }
      setUninstallTarget(null);
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setUninstalling(false);
    }
  };

  const diagnoseRelease = (ns: string, releaseName: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildHelmReleaseDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace: ns,
      releaseName,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<HelmReleaseItem>[] = [
    {
      header: t('helm.columns.name', { defaultValue: 'Release' }), headClassName: 'w-[18%]', sortKey: 'name',
      render: (r) => (
        <TruncatedText
          text={r.name}
          mono
          onClick={() => setInspectTarget({ namespace: r.namespace, name: r.name })}
          className="font-medium hover:text-primary hover:underline"
        />
      ),
    },
    {
      header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', sortKey: 'namespace',
      render: (r) => <TruncatedBadge variant="secondary" text={r.namespace} className="font-mono text-[11px]" />,
    },
    {
      header: t('workloads.columns.status'), headClassName: 'w-[11%]', sortKey: 'status',
      render: (r) => <StatusBadge status={helmStatusVariant(r.status)} dot label={r.status} />,
    },
    {
      header: t('helm.columns.revision', { defaultValue: 'Revision' }), headClassName: 'w-[8%]', sortKey: 'revision', sortValue: (r) => r.revision,
      cellClassName: 'font-mono text-xs',
      render: (r) => `#${r.revision}`,
    },
    {
      header: t('helm.columns.chart', { defaultValue: 'Chart' }), headClassName: 'w-[19%]', sortKey: 'chart',
      cellClassName: 'font-mono text-xs',
      render: (r) => <TruncatedText text={`${r.chart}-${r.chart_version}`} mono />,
    },
    {
      header: t('helm.columns.appVersion', { defaultValue: 'App Version' }), headClassName: 'w-[10%]',
      cellClassName: 'font-mono text-xs text-muted-foreground',
      render: (r) => r.app_version || '—',
    },
    {
      header: t('helm.columns.updated', { defaultValue: 'Updated' }), headClassName: 'w-[14%]', sortKey: 'updated',
      cellClassName: 'whitespace-nowrap text-xs text-muted-foreground',
      render: (r) => formatDateTime(r.updated),
    },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[8%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (r) => (
        <RowInspectDeleteActions
          compact
          inspectLabel={r.name}
          inspectMenuLabel={t('workloads.actions.viewDetail')}
          deleteLabel={t('helm.actions.uninstall', { defaultValue: 'Uninstall {{name}}', name: r.name })}
          deleteMenuLabel={t('helm.actions.uninstallBtn', { defaultValue: 'Uninstall' })}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnoseRelease(r.namespace, r.name) : undefined}
          onInspect={() => setInspectTarget({ namespace: r.namespace, name: r.name })}
          onDelete={() => setUninstallTarget({ namespace: r.namespace, name: r.name })}
        />
      ),
    },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('helm.title', { defaultValue: 'Helm Releases' })}
        description={t('helm.subtitle', { defaultValue: 'Inspect installed Helm releases, values, rendered manifests, revision history, and perform rollbacks or uninstalls.' })}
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
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('helm.searchPlaceholder', { defaultValue: 'Search release name, chart, or app version...' })} />
            <SelectFilter
              value={statusFilter}
              onChange={(v) => { setStatusFilter(v); setPage(1); }}
              ariaLabel={t('workloads.columns.status')}
              width="w-44"
              options={[
                { value: 'all', label: t('workloads.allStatuses') },
                ...HELM_STATUSES.map((s) => ({ value: s, label: s })),
              ]}
            />
          </div>

          <K8sDataTable
            columns={cols}
            items={items}
            rowKey={(r) => `${r.namespace}/${r.name}`}
            loading={loading}
            minWidth="min-w-[1060px] table-fixed"
            sort={sort}
            onSortChange={(next) => { setSort(next); setPage(1); }}
            emptyIcon={<Package className="h-6 w-6 text-muted-foreground" />}
            emptyTitle={t('helm.emptyTitle', { defaultValue: 'No Helm releases found' })}
            emptyDescription={t('helm.emptyDescription', { defaultValue: 'No Helm release secrets or configmaps were found in this namespace.' })}
          />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      {/* Helm Release Detail Drawer */}
      <Sheet open={Boolean(inspectTarget)} onOpenChange={(o) => { if (!o) setInspectTarget(null); }}>
        <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-4xl">
          <SheetHeader className="pr-8">
            <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
              <span>Helm · {inspectTarget?.name}</span>
              {detail && <Badge variant="secondary" className="text-xs">#{detail.revision}</Badge>}
              {detail && <StatusBadge status={helmStatusVariant(detail.status)} dot label={detail.status} />}
            </SheetTitle>
            <SheetDescription className="font-mono text-xs">
              {detail ? `${detail.namespace} · ${detail.chart}-${detail.chart_version}${detail.app_version ? ` (${detail.app_version})` : ''}` : inspectTarget?.namespace}
            </SheetDescription>
            {canUseAI && selectedClusterId && inspectTarget && (
              <div className="flex flex-wrap items-center gap-1.5 pt-2">
                <QuickActionButton tone="indigo" onClick={() => diagnoseRelease(inspectTarget.namespace, inspectTarget.name)}>
                  <Sparkles className="mr-1.5 h-3.5 w-3.5" />
                  {t('ai.aiDiagnose')}
                </QuickActionButton>
              </div>
            )}
          </SheetHeader>

          {detailLoading ? (
            <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
          ) : detailError ? (
            <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{detailError}</div>
          ) : detail && (
            <Tabs defaultValue="overview" className="mt-4 space-y-4">
              <TabsList>
                <TabsTrigger value="overview">{t('helm.detail.tabOverview', { defaultValue: 'Overview & Values' })}</TabsTrigger>
                <TabsTrigger value="manifest">{t('helm.detail.tabManifest', { defaultValue: 'Manifest' })}</TabsTrigger>
                <TabsTrigger value="history">
                  <History className="mr-1.5 h-3.5 w-3.5" />
                  {t('helm.detail.tabHistory', { defaultValue: 'History ({{count}})', count: history.length })}
                </TabsTrigger>
              </TabsList>

              <TabsContent value="overview" className="space-y-4">
                <dl className="grid gap-3 rounded-lg border bg-muted/20 p-4 text-xs sm:grid-cols-3">
                  <div><dt className="text-muted-foreground">{t('helm.columns.chart', { defaultValue: 'Chart' })}</dt><dd className="mt-1 font-mono font-medium">{detail.chart}-{detail.chart_version}</dd></div>
                  <div><dt className="text-muted-foreground">{t('helm.columns.appVersion', { defaultValue: 'App Version' })}</dt><dd className="mt-1 font-mono">{detail.app_version || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">{t('helm.detail.storageType', { defaultValue: 'Storage Backend' })}</dt><dd className="mt-1 font-mono">{detail.storage_type}</dd></div>
                  <div><dt className="text-muted-foreground">{t('helm.detail.firstDeployed', { defaultValue: 'First Deployed' })}</dt><dd className="mt-1">{formatDateTime(detail.first_deployed)}</dd></div>
                  <div><dt className="text-muted-foreground">{t('helm.columns.updated', { defaultValue: 'Updated' })}</dt><dd className="mt-1">{formatDateTime(detail.updated)}</dd></div>
                  <div><dt className="text-muted-foreground">{t('helm.detail.description', { defaultValue: 'Description' })}</dt><dd className="mt-1">{detail.description || '—'}</dd></div>
                </dl>

                {detail.notes && (
                  <div className="space-y-1.5">
                    <div className="text-xs font-semibold text-muted-foreground">{t('helm.detail.notes', { defaultValue: 'Release Notes' })}</div>
                    <pre className="max-h-44 overflow-auto rounded-lg border bg-muted/30 p-3 font-mono text-[11px] whitespace-pre-wrap">{detail.notes}</pre>
                  </div>
                )}

                {detail.resources.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="text-xs font-semibold text-muted-foreground">{t('helm.detail.resources', { defaultValue: 'Managed Resources ({{count}})', count: detail.resources.length })}</div>
                    <div className="max-h-48 divide-y overflow-auto rounded-lg border text-xs">
                      {detail.resources.map((res, idx) => (
                        <div key={`${res.kind}:${res.name}:${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-1.5 font-mono">
                          <span><Badge variant="outline" className="mr-2 text-[10px]">{res.kind}</Badge>{res.name}</span>
                          <span className="text-muted-foreground">{res.namespace || 'cluster'} · {res.api_version}</span>
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="inline-flex items-center rounded-md border bg-muted/40 p-0.5 text-xs">
                      <button type="button" onClick={() => setValuesMode('user')} className={`rounded px-2.5 py-1 ${valuesMode === 'user' ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground'}`}>
                        {t('helm.detail.userValues', { defaultValue: 'User Values' })}
                      </button>
                      {detail.default_values_yaml && (
                        <button type="button" onClick={() => setValuesMode('defaults')} className={`rounded px-2.5 py-1 ${valuesMode === 'defaults' ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground'}`}>
                          {t('helm.detail.defaultValues', { defaultValue: 'Chart Defaults' })}
                        </button>
                      )}
                    </div>
                    <Button
                      type="button" size="sm" variant="outline"
                      onClick={async () => {
                        const txt = valuesMode === 'user' ? (detail.values_yaml || '{}') : (detail.default_values_yaml || '');
                        await navigator.clipboard.writeText(txt);
                        toast.success(t('k8sResources.detail.copied'));
                      }}
                    >
                      <Copy className="mr-1.5 h-3.5 w-3.5" />{t('yamlEditor.copy')}
                    </Button>
                  </div>
                  <LineNumberedYamlEditor
                    value={(valuesMode === 'user' ? detail.values_yaml : detail.default_values_yaml) || '# empty values'}
                    readOnly
                    minHeight={300}
                    ariaLabel={t('helm.detail.valuesAriaLabel', { defaultValue: 'Helm Values YAML' })}
                  />
                </div>
              </TabsContent>

              <TabsContent value="manifest" className="space-y-2">
                <div className="flex justify-end">
                  <Button
                    type="button" size="sm" variant="outline"
                    onClick={async () => {
                      await navigator.clipboard.writeText(detail.manifest || '');
                      toast.success(t('k8sResources.detail.copied'));
                    }}
                  >
                    <Copy className="mr-1.5 h-3.5 w-3.5" />{t('yamlEditor.copy')}
                  </Button>
                </div>
                <LineNumberedYamlEditor
                  value={detail.manifest || '# empty manifest'}
                  readOnly
                  minHeight={460}
                  ariaLabel={t('helm.detail.manifestAriaLabel', { defaultValue: 'Helm Manifest YAML' })}
                />
              </TabsContent>

              <TabsContent value="history" className="space-y-2">
                {history.length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                    {t('helm.detail.noHistory', { defaultValue: 'No revision history available.' })}
                  </p>
                ) : (
                  <div className="divide-y rounded-lg border text-xs">
                    {history.map((rev) => (
                      <div key={rev.revision} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                        <div className="space-y-0.5">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-mono font-semibold">#{rev.revision}</span>
                            <StatusBadge status={helmStatusVariant(rev.status)} dot label={rev.status} />
                            <span className="font-mono text-muted-foreground">{rev.chart}-{rev.chart_version}</span>
                            {rev.revision === detail.revision && (
                              <Badge variant="secondary" className="text-[10px]">{t('workloads.detail.currentRevision')}</Badge>
                            )}
                          </div>
                          <div className="text-muted-foreground">
                            {formatDateTime(rev.updated)}{rev.description ? ` · ${rev.description}` : ''}
                          </div>
                        </div>
                        {canWrite && rev.revision !== detail.revision && (
                          <Button type="button" size="sm" variant="outline" onClick={() => setRollbackRev(rev.revision)}>
                            <RotateCcw className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.rollback')}
                          </Button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </TabsContent>
            </Tabs>
          )}
        </SheetContent>
      </Sheet>

      {/* Rollback Confirmation */}
      <Dialog open={rollbackRev !== null} onOpenChange={(o) => { if (!o && !rollingBack) setRollbackRev(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('helm.rollbackDialog.title', { defaultValue: 'Rollback Helm Release' })}</DialogTitle>
            <DialogDescription>
              {t('helm.rollbackDialog.description', { defaultValue: 'Rollback release "{{name}}" to revision #{{rev}}?', name: inspectTarget?.name ?? '', rev: rollbackRev ?? 0 })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={rollingBack} onClick={() => setRollbackRev(null)}>{t('common.actions.cancel')}</Button>
            <Button type="button" disabled={rollingBack} onClick={() => void handleRollback()}>
              {rollingBack ? t('yamlEditor.applying') : t('workloads.detail.rollback')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDeleteDialog
        open={Boolean(uninstallTarget)}
        title={t('helm.uninstallDialog.title', { defaultValue: 'Uninstall Helm Release' })}
        description={t('helm.uninstallDialog.description', { defaultValue: 'Permanently uninstall Helm release "{{name}}" and remove its managed Kubernetes resources?', name: uninstallTarget?.name ?? '' })}
        confirmLabel={t('helm.actions.uninstallBtn', { defaultValue: 'Uninstall' })}
        busy={uninstalling}
        onClose={() => setUninstallTarget(null)}
        onConfirm={handleUninstall}
      />
    </div>
  );
}
