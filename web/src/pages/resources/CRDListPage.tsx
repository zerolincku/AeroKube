import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowLeft, Eye, FileCode2, Network, Puzzle, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type CRDItem, type CustomObjectDetail, type CustomObjectItem } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  ClusterOnlySelector, ConfirmDeleteDialog, K8sDataTable, SearchInput,
  SelectFilter, TopologyDialog, YamlDetailSheet, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

export default function CRDListPage() {
  const { t } = useTranslation();
  const canWrite = can(useStore((s) => s.identity), 'resources.write');
  const {
    clusters, clustersLoaded, selectedClusterId, setClusterId,
    namespaces, namespacesLoading, selectedNamespace, setNamespace,
  } = useClusterNamespaceContext();

  const [selectedCRD, setSelectedCRD] = useState<CRDItem | null>(null);
  const [selectedVersion, setSelectedVersion] = useState('');
  const [crdSearch, setCrdSearch] = useState('');
  const [scopeFilter, setScopeFilter] = useState('all');
  const [crdPage, setCrdPage] = useState(1);
  const [crdPageSize, setCrdPageSize] = useState(20);

  const [objSearch, setObjSearch] = useState('');
  const [objPage, setObjPage] = useState(1);
  const [objPageSize, setObjPageSize] = useState(20);
  const [inspectObj, setInspectObj] = useState<CustomObjectItem | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<CustomObjectItem | null>(null);
  const [logPodTarget, setLogPodTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<CustomObjectItem | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const handleClusterChange = (id: string) => {
    setClusterId(id); setSelectedCRD(null); setSelectedVersion(''); setCrdPage(1); setObjPage(1);
  };

  const crdFetcher = useCallback(
    () => selectedClusterId && !selectedCRD
      ? k8sResourcesApi.listCRDs(selectedClusterId, { page: crdPage, page_size: crdPageSize, q: crdSearch.trim() || undefined, scope: scopeFilter === 'all' ? undefined : scopeFilter })
      : Promise.resolve(null),
    [selectedClusterId, selectedCRD, crdPage, crdPageSize, crdSearch, scopeFilter],
  );
  const { data: crdData, loading: crdLoading, error: crdError, refetch: refreshCRDs } = useFetchData(crdFetcher, {
    requestKey: `crds:${selectedClusterId}:${selectedCRD ? '1' : '0'}:${crdPage}:${crdPageSize}:${crdSearch}:${scopeFilter}`,
  });

  const isNamespacedCRD = selectedCRD?.scope?.toLowerCase() === 'namespaced';
  const effectiveVersion = selectedVersion || selectedCRD?.preferred_version || '';

  const objFetcher = useCallback(
    () => selectedClusterId && selectedCRD
      ? k8sResourcesApi.listCustomObjects(selectedClusterId, selectedCRD.name, {
          page: objPage, page_size: objPageSize,
          namespace: isNamespacedCRD ? selectedNamespace : undefined,
          version: effectiveVersion, q: objSearch.trim() || undefined,
        })
      : Promise.resolve(null),
    [selectedClusterId, selectedCRD, objPage, objPageSize, isNamespacedCRD, selectedNamespace, effectiveVersion, objSearch],
  );
  const { data: objData, loading: objLoading, error: objError, refetch: refreshObjects } = useFetchData(objFetcher, {
    requestKey: `crd-objs:${selectedClusterId}:${selectedCRD?.name ?? ''}:${objPage}:${objPageSize}:${isNamespacedCRD ? selectedNamespace : ''}:${selectedVersion}:${objSearch}`,
  });

  const handleOpenCRD = (crd: CRDItem) => {
    setSelectedCRD(crd); setSelectedVersion(crd.preferred_version || crd.versions[0] || ''); setObjSearch(''); setObjPage(1);
  };

  const crdCols: K8sColumn<CRDItem>[] = [
    {
      header: t('crds.columns.kind'), headClassName: 'w-[25%]',
      render: (crd) => (
        <div className="min-w-0">
          <button type="button" onClick={() => handleOpenCRD(crd)} className="block max-w-full truncate text-left font-medium text-primary hover:underline">{crd.kind}</button>
          <TruncatedText text={crd.name} mono className="text-xs text-muted-foreground" />
        </div>
      ),
    },
    { header: t('crds.columns.group'), headClassName: 'w-[19%]', cellClassName: 'font-mono text-xs', render: (c) => <TruncatedText text={c.group} /> },
    { header: t('crds.columns.scope'), headClassName: 'w-[11%]', render: (c) => <Badge variant={c.scope === 'Namespaced' ? 'secondary' : 'outline'}>{c.scope}</Badge> },
    {
      header: t('crds.columns.versions'), headClassName: 'w-[10%]',
      render: (c) => (
        <div className="flex flex-wrap gap-1">
          {c.versions.map((v) => <Badge key={v} variant={v === c.preferred_version ? 'default' : 'outline'} className="font-mono text-[11px]">{v}</Badge>)}
        </div>
      ),
    },
    { header: t('crds.columns.status'), headClassName: 'w-[11%]', render: (c) => <StatusBadge status={c.established ? 'ready' : 'pending'} dot label={c.established ? 'Established' : 'Pending'} /> },
    { header: t('crds.columns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (c) => formatDateTime(c.created_at) },
    {
      header: t('crds.columns.actions'), headClassName: 'w-[11%] text-right', cellClassName: 'text-right',
      render: (c) => <Button size="sm" variant="outline" className="h-7 px-2 text-xs" onClick={() => handleOpenCRD(c)}><Eye className="mr-1 h-3.5 w-3.5" />{t('crds.actions.viewObjects')}</Button>,
    },
  ];

  const objCols: K8sColumn<CustomObjectItem>[] = [
    {
      header: t('crds.objectColumns.name'), cellClassName: 'font-mono text-xs font-medium',
      render: (o) => <button type="button" onClick={() => setInspectObj(o)} className="text-left text-primary hover:underline"><TruncatedText text={o.name} className="max-w-[240px]" /></button>,
    },
    ...(isNamespacedCRD ? [{ header: 'Namespace', render: (o: CustomObjectItem) => <TruncatedBadge text={o.namespace || '—'} className="max-w-[160px]" /> }] : []),
    { header: t('crds.objectColumns.apiVersion'), cellClassName: 'font-mono text-xs text-muted-foreground', render: (o) => o.api_version },
    { header: t('crds.objectColumns.status'), render: (o) => o.status ? <Badge variant="secondary" className="text-xs">{o.status}</Badge> : <span className="text-xs text-muted-foreground">—</span> },
    { header: t('crds.objectColumns.createdAt'), cellClassName: 'text-xs text-muted-foreground', render: (o) => formatDateTime(o.created_at) },
    {
      header: t('crds.columns.actions'), headClassName: 'text-right', cellClassName: 'pr-4 text-right',
      render: (o) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: o.name })}>
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setInspectObj(o)}>{t('crds.actions.inspectYaml')}</ActionMenuItem>
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget(o)}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteTarget(o)}>{t('crds.actions.delete')}</ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const crdItems = crdData?.items ?? [];
  const objItems = objData?.items ?? [];

  return (
    <div className="space-y-6">
      <PageHeader
        title={selectedCRD ? `${selectedCRD.kind} (${selectedCRD.name})` : t('crds.title')}
        description={selectedCRD ? t('crds.objectsSubtitle', { group: selectedCRD.group, scope: selectedCRD.scope }) : t('crds.subtitle')}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            {selectedCRD && isNamespacedCRD ? (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={handleClusterChange} onNamespaceChange={(ns) => { setNamespace(ns); setObjPage(1); }}
                onRefresh={() => void refreshObjects()} refreshing={objLoading}
              />
            ) : (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId} onClusterChange={handleClusterChange}
                onRefresh={() => void (selectedCRD ? refreshObjects() : refreshCRDs())}
                refreshing={selectedCRD ? objLoading : crdLoading}
                ariaLabel={t('clusters.nav')} showCode={false} width="w-48" triggerClassName="h-8 text-xs"
                refreshLabel={t('rbac.refresh')}
              />
            )}
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}><FileCode2 className="mr-1.5 h-4 w-4" />{t('crds.actions.applyYaml')}</Button>
            )}
          </div>
        )}
      </PageHeader>

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : !selectedCRD ? (
        <>
          <ErrorNotice error={crdError} retry={() => void refreshCRDs()} />
          <Card>
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <SearchInput value={crdSearch} onChange={(v) => { setCrdSearch(v); setCrdPage(1); }} placeholder={t('crds.searchPlaceholder')} className="min-w-[260px] flex-1" />
                <SelectFilter
                  value={scopeFilter} onChange={(v) => { setScopeFilter(v); setCrdPage(1); }} ariaLabel={t('crds.columns.scope')}
                  options={[{ value: 'all', label: t('crds.scopeAll') }, { value: 'Namespaced', label: 'Namespaced' }, { value: 'Cluster', label: 'Cluster' }]}
                />
              </div>
              <K8sDataTable columns={crdCols} items={crdItems} rowKey={(c) => c.name} loading={crdLoading} minWidth="min-w-[760px] table-fixed" dimOnLoading roundedBorder emptyIcon={<Puzzle className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('crds.emptyTitle')} emptyDescription={t('crds.emptyDescription')} />
              {crdItems.length > 0 && (
                <ServerPaginationBar page={crdPage} pageSize={crdPageSize} total={crdData?.total ?? 0} onPageChange={setCrdPage} onPageSizeChange={(n) => { setCrdPageSize(n); setCrdPage(1); }} className="border-t-0 px-0 pb-0" />
              )}
            </CardContent>
          </Card>
        </>
      ) : (
        <>
          <ErrorNotice error={objError} retry={() => void refreshObjects()} />
          <Card>
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <Button size="sm" variant="outline" onClick={() => setSelectedCRD(null)}>
                  <ArrowLeft className="mr-1.5 h-4 w-4" />{t('crds.actions.backToCrds')}
                </Button>
                <SearchInput value={objSearch} onChange={(v) => { setObjSearch(v); setObjPage(1); }} placeholder={t('crds.searchObjectsPlaceholder')} className="min-w-[220px] flex-1" />
                {selectedCRD.versions.length > 1 && (
                  <SelectFilter value={selectedVersion} onChange={(v) => { setSelectedVersion(v); setObjPage(1); }} ariaLabel={t('crds.columns.versions')} width="w-36" options={selectedCRD.versions.map((v) => ({ value: v, label: v }))} />
                )}
              </div>
              <K8sDataTable columns={objCols} items={objItems} rowKey={(o) => `${o.namespace ?? ''}:${o.name}`} loading={objLoading} minWidth="" dimOnLoading roundedBorder emptyIcon={<Puzzle className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('crds.emptyObjectsTitle')} emptyDescription={t('crds.emptyObjectsDescription')} />
              {objItems.length > 0 && (
                <ServerPaginationBar page={objPage} pageSize={objPageSize} total={objData?.total ?? 0} onPageChange={setObjPage} onPageSizeChange={(n) => { setObjPageSize(n); setObjPage(1); }} className="border-t-0 px-0 pb-0" />
              )}
            </CardContent>
          </Card>
        </>
      )}

      <YamlDetailSheet<CustomObjectDetail>
        open={Boolean(inspectObj && selectedCRD)}
        loadKey={inspectObj && selectedCRD ? `${selectedClusterId}:${selectedCRD.name}:${selectedVersion}:${inspectObj.namespace ?? ''}:${inspectObj.name}` : ''}
        title={
          <>
            <span>{inspectObj?.name}</span>
            {inspectObj?.namespace && <Badge variant="outline" className="font-mono text-xs">{inspectObj.namespace}</Badge>}
            {selectedCRD && <Badge variant="secondary" className="font-mono text-xs">{selectedCRD.kind}</Badge>}
          </>
        }
        description={selectedCRD ? `${selectedCRD.group}/${effectiveVersion}` : ''}
        resourceLabel={inspectObj ? `${selectedCRD?.kind ?? 'CR'}/${inspectObj.name}` : undefined}
        canWrite={canWrite}
        successMessage={inspectObj ? t('crds.toast.updated', { name: inspectObj.name }) : undefined}
        load={() => k8sResourcesApi.getCustomObject(selectedClusterId, selectedCRD!.name, inspectObj!.name, { namespace: inspectObj!.namespace || undefined, version: selectedVersion || undefined })}
        save={(nextYaml) => k8sResourcesApi.applyCustomObjectYAML(selectedClusterId, selectedCRD!.name, inspectObj!.name, nextYaml, { namespace: inspectObj!.namespace || undefined, version: selectedVersion || undefined })}
        renderSummary={(d) => (
          <div className="grid grid-cols-2 gap-3 rounded-lg border bg-muted/20 p-3 text-xs sm:grid-cols-3">
            <div><div className="text-muted-foreground">{t('crds.objectColumns.apiVersion')}</div><div className="mt-1 font-mono font-medium">{d.api_version}</div></div>
            <div><div className="text-muted-foreground">{t('crds.objectColumns.status')}</div><div className="mt-1 font-medium">{d.status || '—'}</div></div>
            <div><div className="text-muted-foreground">{t('crds.objectColumns.createdAt')}</div><div className="mt-1">{formatDateTime(d.created_at)}</div></div>
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectObj(null); }}
        onSaved={() => void refreshObjects()}
      />

      <TopologyDialog
        open={Boolean(topologyTarget && selectedCRD)}
        clusterId={selectedClusterId}
        namespace={topologyTarget?.namespace}
        titleSuffix={`${selectedCRD?.kind ?? ''} / ${topologyTarget?.name ?? ''}`}
        customObject={topologyTarget && selectedCRD ? { crdName: selectedCRD.name, version: effectiveVersion, objectName: topologyTarget.name } : undefined}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setLogPodTarget({ name: podName, namespace: podNs || topologyTarget?.namespace || 'default' })}
      />

      <PodDetailSheet open={Boolean(logPodTarget)} clusterId={selectedClusterId} namespace={logPodTarget?.namespace ?? ''} podName={logPodTarget?.name ?? ''} initialTab="logs" onOpenChange={(o) => { if (!o) setLogPodTarget(null); }} />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('crds.deleteDialog.title')}
        description={t('crds.deleteDialog.description', { kind: selectedCRD?.kind ?? '', name: deleteTarget?.name ?? '' })}
        confirmLabel={deleting ? t('crds.actions.deleting') : t('crds.actions.delete')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!selectedClusterId || !selectedCRD || !deleteTarget) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deleteCustomObject(selectedClusterId, selectedCRD.name, deleteTarget.name, { namespace: deleteTarget.namespace || undefined, version: effectiveVersion });
            toast.success(t('crds.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void refreshObjects();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void (selectedCRD ? refreshObjects() : refreshCRDs())} />
    </div>
  );
}
