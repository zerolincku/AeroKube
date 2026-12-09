import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FileCode2, LockKeyhole, Network, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ConfigMapItem, type SecretItem, type ServiceItem } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ResourceDetailSheet, type InspectResourceTarget } from '@/components/resource-actions/ResourceDetailSheets';
import {
  ConfirmDeleteDialog, K8sDataTable, OverflowPillList, RowInspectDeleteActions,
  SearchInput, type K8sColumn,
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

function ResourcePageView({ resourceType }: { resourceType: ResourceKindTab }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canRevealSecret = can(identity, 'resources.secrets.read');
  const canWrite = can(identity, resourceType === 'secrets' ? 'resources.secrets.write' : 'resources.write');

  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [inspectTarget, setInspectTarget] = useState<InspectResourceTarget | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<InspectResourceTarget | null>(null);
  const [deleting, setDeleting] = useState(false);

  const fetchResources = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as (ServiceItem | ConfigMapItem | SecretItem)[], total: 0 };
    const q = { page, page_size: pageSize, search: search.trim() || undefined };
    if (resourceType === 'services') return k8sResourcesApi.listServices(selectedClusterId, selectedNamespace, q);
    if (resourceType === 'configmaps') return k8sResourcesApi.listConfigMaps(selectedClusterId, selectedNamespace, q);
    return k8sResourcesApi.listSecrets(selectedClusterId, selectedNamespace, q);
  }, [selectedClusterId, selectedNamespace, resourceType, page, pageSize, search]);

  const { data, loading, error, refetch: loadData, mutate } = useFetchData(fetchResources, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${resourceType}:${page}:${pageSize}:${search}`,
  });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const kind = INSPECT_KIND[resourceType];

  const nameCell = (item: { name: string; namespace: string }) => (
    <TruncatedText text={item.name} mono onClick={() => setInspectTarget({ kind, name: item.name, namespace: item.namespace })} className="font-medium hover:text-primary hover:underline" />
  );
  const nsCell = (item: { namespace: string }) => <TruncatedBadge variant="secondary" text={item.namespace} className="font-mono text-[11px] font-normal" />;
  const actionsCell = (item: { name: string; namespace: string }) => (
    <RowInspectDeleteActions
      inspectLabel={t(DETAIL_TITLE_KEY[resourceType], { name: item.name })}
      deleteLabel={t('k8sResources.actions.delete', { name: item.name })}
      canWrite={canWrite}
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
    { header: t('k8sResources.serviceColumns.name'), headClassName: 'w-[17%]', render: nameCell },
    { header: t('k8sResources.serviceColumns.namespace'), headClassName: 'w-[12%]', render: nsCell },
    { header: t('k8sResources.serviceColumns.type'), headClassName: 'w-[10%]', render: (s) => <Badge variant="outline" className="font-mono text-[11px]">{s.type || 'ClusterIP'}</Badge> },
    { header: t('k8sResources.serviceColumns.clusterIP'), headClassName: 'w-[12%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (s) => s.cluster_ip || 'None' },
    {
      header: t('k8sResources.serviceColumns.ports'), headClassName: 'w-[18%]',
      render: (s) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {s.ports.length > 0
            ? s.ports.map((p, i) => <TruncatedBadge key={`${p.port}-${i}`} variant="secondary" text={`${p.port}:${p.target_port}/${p.protocol}${p.node_port ? ` (${p.node_port})` : ''}`} className="font-mono text-[10px]" />)
            : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    { header: t('k8sResources.serviceColumns.selector'), headClassName: 'w-[12%]', cellClassName: 'text-xs text-muted-foreground', render: (s) => <TruncatedText mono text={Object.entries(s.selector || {}).map(([k, v]) => `${k}=${v}`).join(', ') || '—'} /> },
    { header: t('k8sResources.serviceColumns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (s) => formatDateTime(s.created_at) },
    { header: t('k8sResources.serviceColumns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const cmCols: K8sColumn<ConfigMapItem>[] = [
    { header: t('k8sResources.configColumns.name'), headClassName: 'w-[22%]', render: nameCell },
    { header: t('k8sResources.configColumns.namespace'), headClassName: 'w-[14%]', render: nsCell },
    { header: t('k8sResources.configColumns.keys'), headClassName: 'w-[37%]', render: (cm) => keysCell(cm.keys, 4) },
    { header: t('k8sResources.configColumns.count'), headClassName: 'w-[8%]', cellClassName: 'font-mono text-xs', render: (cm) => cm.data_count },
    { header: t('k8sResources.configColumns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (cm) => formatDateTime(cm.created_at) },
    { header: t('k8sResources.configColumns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const secCols: K8sColumn<SecretItem>[] = [
    { header: t('k8sResources.secretColumns.name'), headClassName: 'w-[19%]', render: nameCell },
    { header: t('k8sResources.secretColumns.namespace'), headClassName: 'w-[13%]', render: nsCell },
    { header: t('k8sResources.secretColumns.type'), headClassName: 'w-[18%]', cellClassName: 'text-xs text-muted-foreground', render: (s) => <TruncatedText text={s.type} mono /> },
    { header: t('k8sResources.secretColumns.keys'), headClassName: 'w-[24%]', render: (s) => keysCell(s.keys, 3) },
    { header: t('k8sResources.secretColumns.count'), headClassName: 'w-[7%]', cellClassName: 'font-mono text-xs', render: (s) => s.data_count },
    { header: t('k8sResources.secretColumns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (s) => formatDateTime(s.created_at) },
    { header: t('k8sResources.secretColumns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: actionsCell },
  ];

  const emptyIcon = resourceType === 'services' ? <Network className="h-6 w-6 text-muted-foreground" /> : resourceType === 'configmaps' ? <FileCode2 className="h-6 w-6 text-muted-foreground" /> : <LockKeyhole className="h-6 w-6 text-muted-foreground" />;

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`k8sResources.pages.${resourceType}.title`)} description={t(`k8sResources.pages.${resourceType}.subtitle`)}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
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
        <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b bg-muted/20 p-4 sm:flex-row sm:items-center sm:justify-between">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t(`k8sResources.pages.${resourceType}.searchPlaceholder`)} />
          </div>

          {resourceType === 'services' ? (
            <K8sDataTable columns={svcCols} items={items as ServiceItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1100px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : resourceType === 'configmaps' ? (
            <K8sDataTable columns={cmCols} items={items as ConfigMapItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1000px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : (
            <K8sDataTable columns={secCols} items={items as SecretItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1040px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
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
    </div>
  );
}

export function ServiceListPage() { return <ResourcePageView resourceType="services" />; }
export function ConfigMapListPage() { return <ResourcePageView resourceType="configmaps" />; }
export function SecretListPage() { return <ResourcePageView resourceType="secrets" />; }
