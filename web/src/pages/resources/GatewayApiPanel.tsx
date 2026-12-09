import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Globe, Layers3, Network } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type GatewayAPICapabilities, type GatewayClassDetail, type GatewayClassItem,
  type GatewayDetail, type GatewayItem, type HTTPRouteDetail, type HTTPRouteItem,
} from '@/api/modules/k8sResources';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { useFetchData } from '@/hooks/use-fetch-data';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { ErrorNotice } from '@/components/rbac/shared';
import {
  ConfirmDeleteDialog, K8sDataTable, OverflowPillList, RowInspectDeleteActions,
  SearchInput, YamlDetailSheet, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Card, CardContent } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

export type GatewayApiTab = 'httproutes' | 'gateways' | 'gatewayclasses';
interface InspectTarget { kind: GatewayApiTab; name: string; namespace?: string; }

const KIND_LABELS: Record<GatewayApiTab, string> = {
  httproutes: 'HTTPRoute',
  gateways: 'Gateway',
  gatewayclasses: 'GatewayClass',
};

export function GatewayApiPanel({
  tab, clusterId, namespace, canWrite, capabilities, capabilitiesLoading, refreshNonce, onLoadingChange,
}: {
  tab: GatewayApiTab; clusterId: string; namespace: string; canWrite: boolean;
  capabilities: GatewayAPICapabilities | null; capabilitiesLoading: boolean;
  refreshNonce: number; onLoadingChange?: (loading: boolean) => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [inspectTarget, setInspectTarget] = useState<InspectTarget | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<InspectTarget | null>(null);
  const [deleting, setDeleting] = useState(false);

  const isClusterScoped = tab === 'gatewayclasses';
  const apiVersion = tab === 'httproutes' ? capabilities?.http_route_version : tab === 'gateways' ? capabilities?.gateway_version : capabilities?.gateway_class_version;
  const versionAvailable = Boolean(apiVersion);

  const fetcher = useCallback(async () => {
    if (!clusterId || !versionAvailable) return { tab, items: [] as (HTTPRouteItem | GatewayItem | GatewayClassItem)[], total: 0 };
    const q = { page, page_size: pageSize, search: debouncedSearch || undefined };
    const res = tab === 'httproutes'
      ? await k8sResourcesApi.listHTTPRoutes(clusterId, namespace, q)
      : tab === 'gateways'
      ? await k8sResourcesApi.listGateways(clusterId, namespace, q)
      : await k8sResourcesApi.listGatewayClasses(clusterId, q);
    return { tab, items: res.items as (HTTPRouteItem | GatewayItem | GatewayClassItem)[], total: res.total };
  }, [clusterId, namespace, tab, versionAvailable, page, pageSize, debouncedSearch]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `${clusterId}:${isClusterScoped ? 'cluster' : namespace}:${tab}:${versionAvailable}:${page}:${pageSize}:${debouncedSearch}:${refreshNonce}`,
  });

  useEffect(() => { onLoadingChange?.(loading || capabilitiesLoading); }, [loading, capabilitiesLoading, onLoadingChange]);

  const items = data?.tab === tab ? data.items : [];
  const total = data?.tab === tab ? data.total : 0;

  if (!capabilitiesLoading && !versionAvailable) {
    return (
      <Card className="overflow-hidden">
        <CardContent className="py-12">
          <EmptyState icon={<Network className="h-6 w-6 text-muted-foreground" />} title={t('k8sResources.gatewayApi.notInstalledTitle')} description={t('k8sResources.gatewayApi.notInstalledDesc')} />
        </CardContent>
      </Card>
    );
  }

  const actionsCell = (kind: GatewayApiTab, name: string, ns?: string) => (
    <RowInspectDeleteActions
      compact inspectLabel={name} deleteLabel={t('k8sResources.actions.delete', { name })} canWrite={canWrite}
      onInspect={() => setInspectTarget({ kind, name, namespace: ns })}
      onDelete={() => setDeleteTarget({ kind, name, namespace: ns })}
    />
  );

  const goService = (ns: string, name: string) =>
    navigate(`${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(clusterId)}&ns=${encodeURIComponent(ns)}&search=${encodeURIComponent(name)}`);

  const routeCols: K8sColumn<HTTPRouteItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[16%]', render: (hr) => <TruncatedText text={hr.name} mono onClick={() => setInspectTarget({ kind: 'httproutes', name: hr.name, namespace: hr.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', render: (hr) => <TruncatedBadge variant="secondary" text={hr.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('k8sResources.gatewayApi.columns.parentGateways'), headClassName: 'w-[16%]',
      render: (hr) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {hr.parent_refs.length > 0 ? hr.parent_refs.slice(0, 2).map((p, i) => <TruncatedBadge key={`${p.namespace}/${p.name}-${i}`} variant="outline" text={p.section_name ? `${p.name}:${p.section_name}` : p.name} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.ingressColumns.hosts'), headClassName: 'w-[16%]',
      render: (hr) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {hr.hostnames.length > 0 ? hr.hostnames.slice(0, 2).map((h) => <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">*</span>}
        </div>
      ),
    },
    {
      header: t('k8sResources.ingressColumns.rules'), headClassName: 'w-[21%]',
      render: (hr) => (
        <OverflowPillList
          items={hr.rules} max={2} empty="" title={t('k8sResources.ingressColumns.rules')} popoverWidth="w-96" layout="col"
          renderItem={(rule, i) => {
            const m = rule.matches[0] || '/', b = rule.backends[0], lbl = b ? `${b.name}${b.port ? `:${b.port}` : ''}` : '—';
            return b?.kind === 'Service'
              ? <button key={`${i}-${lbl}`} type="button" onClick={() => goService(b.namespace || hr.namespace, b.name)} className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] text-primary hover:bg-muted" title={`${m} → ${lbl}`}>{m} → {lbl}</button>
              : <TruncatedBadge key={`${i}-${lbl}`} variant="outline" text={`${m} → ${lbl}`} className="font-mono text-[10px] font-normal" />;
          }}
          renderPopoverItem={(rule, i) => {
            const m = rule.matches.join(', ') || '/', b = rule.backends[0];
            const lbl = rule.backends.length > 0 ? rule.backends.map((x) => `${x.name}${x.port ? `:${x.port}` : ''}`).join(', ') : '—';
            return b?.kind === 'Service'
              ? <button key={`${i}-${lbl}`} type="button" onClick={() => goService(b.namespace || hr.namespace, b.name)} className="w-full cursor-pointer break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] text-primary hover:bg-muted">{m} → {lbl}</button>
              : <div key={`${i}-${lbl}`} className="w-full break-all rounded border bg-muted/30 px-2 py-1 font-mono text-[11px] text-foreground">{m} → {lbl}</div>;
          }}
        />
      ),
    },
    { header: t('workloads.columns.status'), headClassName: 'w-[8%]', render: (hr) => <StatusBadge status={hr.accepted && hr.resolved_refs ? 'ready' : 'pending'} dot label={t(hr.accepted && hr.resolved_refs ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', cellClassName: 'text-xs text-muted-foreground', render: (hr) => formatDateTime(hr.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (hr) => actionsCell('httproutes', hr.name, hr.namespace) },
  ];

  const gatewayCols: K8sColumn<GatewayItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[15%]', render: (gw) => <TruncatedText text={gw.name} mono onClick={() => setInspectTarget({ kind: 'gateways', name: gw.name, namespace: gw.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', render: (gw) => <TruncatedBadge variant="secondary" text={gw.namespace} className="font-mono text-[11px] font-normal" /> },
    { header: t('k8sResources.gatewayApi.columns.gatewayClass'), headClassName: 'w-[12%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (gw) => gw.gateway_class_name || '—' },
    {
      header: t('k8sResources.gatewayApi.columns.listeners'), headClassName: 'w-[20%]',
      render: (gw) => (
        <OverflowPillList
          items={gw.listeners} max={2} empty="" title={t('k8sResources.gatewayApi.columns.listeners')}
          renderItem={(l, i) => <TruncatedBadge key={`${l.name}-${i}`} variant="outline" text={`${l.protocol}:${l.port}${l.hostname ? ` (${l.hostname})` : ''}`} className="font-mono text-[10px] font-normal" />}
          renderPopoverItem={(l, i) => <Badge key={`${l.name}-${i}`} variant="secondary" className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal">{l.protocol}:{l.port}{l.hostname ? ` (${l.hostname})` : ''}</Badge>}
        />
      ),
    },
    {
      header: t('k8sResources.gatewayApi.columns.addresses'), headClassName: 'w-[14%]',
      render: (gw) => (
        <div className="flex min-w-0 flex-wrap gap-1">
          {gw.addresses.length > 0 ? gw.addresses.slice(0, 2).map((a) => <TruncatedBadge key={a} text={a} className="font-mono text-[10px] font-normal" />) : <span className="text-xs text-muted-foreground">—</span>}
        </div>
      ),
    },
    { header: t('k8sResources.gatewayApi.columns.routes'), headClassName: 'w-[7%]', cellClassName: 'font-mono text-xs', render: (gw) => gw.attached_routes },
    { header: t('workloads.columns.status'), headClassName: 'w-[9%]', render: (gw) => <StatusBadge status={gw.programmed ? 'ready' : gw.accepted ? 'updating' : 'pending'} dot label={t(gw.programmed ? 'k8sResources.gatewayApi.status.programmed' : gw.accepted ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', cellClassName: 'text-xs text-muted-foreground', render: (gw) => formatDateTime(gw.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (gw) => actionsCell('gateways', gw.name, gw.namespace) },
  ];

  const gcCols: K8sColumn<GatewayClassItem>[] = [
    { header: t('k8sResources.gatewayApi.columns.name'), headClassName: 'w-[18%]', render: (gc) => <TruncatedText text={gc.name} mono onClick={() => setInspectTarget({ kind: 'gatewayclasses', name: gc.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('k8sResources.gatewayApi.columns.controller'), headClassName: 'w-[34%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (gc) => <span title={gc.controller_name}>{gc.controller_name || '—'}</span> },
    { header: t('k8sResources.gatewayApi.columns.description'), headClassName: 'w-[22%]', cellClassName: 'truncate text-xs text-muted-foreground', render: (gc) => <span title={gc.description}>{gc.description || '—'}</span> },
    { header: t('workloads.columns.status'), headClassName: 'w-[10%]', render: (gc) => <StatusBadge status={gc.accepted ? 'ready' : 'pending'} dot label={t(gc.accepted ? 'k8sResources.gatewayApi.status.accepted' : 'k8sResources.gatewayApi.status.pending')} /> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', cellClassName: 'text-xs text-muted-foreground', render: (gc) => formatDateTime(gc.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[5%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (gc) => actionsCell('gatewayclasses', gc.name) },
  ];

  const emptyIcon = tab === 'httproutes' ? <Globe className="h-6 w-6 text-muted-foreground" /> : tab === 'gateways' ? <Network className="h-6 w-6 text-muted-foreground" /> : <Layers3 className="h-6 w-6 text-muted-foreground" />;

  return (
    <>
      <ErrorNotice error={error} retry={() => void refetch()} />
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
          <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t(`k8sResources.gatewayApi.searchPlaceholder.${tab}`)} />
          {capabilities && (
            <Badge variant="outline" className="font-mono text-[11px] font-normal text-muted-foreground">
              gateway.networking.k8s.io/{apiVersion}
            </Badge>
          )}
        </div>

        {tab === 'httproutes' ? (
          <K8sDataTable columns={routeCols} items={items as HTTPRouteItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
        ) : tab === 'gateways' ? (
          <K8sDataTable columns={gatewayCols} items={items as GatewayItem[]} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1120px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
        ) : (
          <K8sDataTable columns={gcCols} items={items as GatewayClassItem[]} rowKey={(i) => i.name} loading={loading} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
        )}

        <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} />
      </Card>

      <YamlDetailSheet<HTTPRouteDetail | GatewayDetail | GatewayClassDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${clusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget ? `${KIND_LABELS[inspectTarget.kind]} / ${inspectTarget.name}` : ''}
        description={inspectTarget?.namespace ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectTarget?.name}
        canWrite={canWrite}
        load={() =>
          inspectTarget!.kind === 'httproutes'
            ? k8sResourcesApi.getHTTPRoute(clusterId, inspectTarget!.namespace ?? '', inspectTarget!.name)
            : inspectTarget!.kind === 'gateways'
            ? k8sResourcesApi.getGateway(clusterId, inspectTarget!.namespace ?? '', inspectTarget!.name)
            : k8sResourcesApi.getGatewayClass(clusterId, inspectTarget!.name)
        }
        save={(nextYAML) =>
          inspectTarget!.kind === 'httproutes'
            ? k8sResourcesApi.applyHTTPRouteYAML(clusterId, inspectTarget!.namespace ?? '', inspectTarget!.name, nextYAML)
            : inspectTarget!.kind === 'gateways'
            ? k8sResourcesApi.applyGatewayYAML(clusterId, inspectTarget!.namespace ?? '', inspectTarget!.name, nextYAML)
            : k8sResourcesApi.applyGatewayClassYAML(clusterId, inspectTarget!.name, nextYAML)
        }
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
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
            if (deleteTarget.kind === 'httproutes') await k8sResourcesApi.deleteHTTPRoute(clusterId, deleteTarget.namespace ?? '', deleteTarget.name);
            else if (deleteTarget.kind === 'gateways') await k8sResourcesApi.deleteGateway(clusterId, deleteTarget.namespace ?? '', deleteTarget.name);
            else await k8sResourcesApi.deleteGatewayClass(clusterId, deleteTarget.name);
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
    </>
  );
}
