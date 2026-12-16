import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Activity, ExternalLink } from 'lucide-react';
import { clustersApi } from '@/api/modules/clusters';
import { type K8sEventItem, type WorkloadKind } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { ALL_NAMESPACES, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, K8sDataTable, SearchInput, SelectFilter,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { NodeDetailSheet } from '@/components/resource-actions/NodeDetailSheet';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { NamespaceDetailSheet } from '@/components/resource-actions/NamespaceDetailSheet';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { StatusBadge } from '@/components/ui/status-badge';
import { TruncatedBadge } from '@/components/ui/truncated-tooltip';

const EVENT_KINDS = [
  'Pod',
  'Node',
  'Deployment',
  'ReplicaSet',
  'StatefulSet',
  'DaemonSet',
  'Job',
  'CronJob',
  'HorizontalPodAutoscaler',
  'PersistentVolumeClaim',
  'Service',
  'Ingress',
  'Namespace',
] as const;

const WORKLOAD_KIND_MAP: Record<string, WorkloadKind> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
  Job: 'jobs',
  CronJob: 'cronjobs',
};

export function ClusterEventsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const canReadWorkloads = can(identity, 'workloads.read');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canReadResources = can(identity, 'resources.read');
  const canReadClusters = can(identity, 'clusters.read');

  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [typeFilter, setTypeFilter] = useState('all');
  const [kindFilter, setKindFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(50);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');

  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string } | null>(null);
  const [inspectNode, setInspectNode] = useState<string | null>(null);
  const [inspectNamespace, setInspectNamespace] = useState<string | null>(null);
  const [inspectWorkload, setInspectWorkload] = useState<{ kind: WorkloadKind; name: string; namespace: string } | null>(null);

  const fetchEvents = useCallback(async () => {
    if (!selectedClusterId) return { items: [] as K8sEventItem[], total: 0, page: 1, page_size: pageSize };
    return clustersApi.listClusterEvents(selectedClusterId, {
      page,
      page_size: pageSize,
      namespace: selectedNamespace && selectedNamespace !== ALL_NAMESPACES ? selectedNamespace : undefined,
      type: typeFilter === 'all' ? undefined : typeFilter,
      involved_kind: kindFilter === 'all' ? undefined : kindFilter,
      search: debouncedSearch.trim() || undefined,
      ...toSortParams(sort),
    });
  }, [selectedClusterId, selectedNamespace, page, pageSize, typeFilter, kindFilter, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetchEvents, {
    requestKey: `cluster-events:${selectedClusterId}:${selectedNamespace}:${page}:${pageSize}:${typeFilter}:${kindFilter}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  const handleJump = (ev: K8sEventItem) => {
    const kind = ev.involved_kind;
    const name = ev.involved_name;
    const ns = ev.namespace || 'default';
    if (!name) return;
    if (kind === 'Pod' && canReadWorkloads) {
      setInspectPod({ name, namespace: ns });
      return;
    }
    if (kind === 'Node' && canReadClusters) {
      setInspectNode(name);
      return;
    }
    if (kind === 'Namespace' && canReadNamespaces) {
      setInspectNamespace(name);
      return;
    }
    const wk = WORKLOAD_KIND_MAP[kind];
    if (wk && canReadWorkloads) {
      setInspectWorkload({ kind: wk, name, namespace: ns });
      return;
    }
    if (kind === 'ReplicaSet' && canReadWorkloads) {
      navigate(`${ROUTE_PATHS.REPLICASETS}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}`);
      return;
    }
    if (kind === 'PersistentVolumeClaim' && canReadResources) {
      navigate(`${ROUTE_PATHS.PVCS}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}`);
      return;
    }
    if (kind === 'Service' && canReadResources) {
      navigate(`${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}&search=${encodeURIComponent(name)}`);
      return;
    }
    if (kind === 'Ingress' && canReadResources) {
      navigate(`${ROUTE_PATHS.INGRESSES}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}`);
    }
  };

  const canJump = (ev: K8sEventItem): boolean => {
    if (!ev.involved_name) return false;
    if (ev.involved_kind === 'Pod' || ev.involved_kind === 'ReplicaSet' || Boolean(WORKLOAD_KIND_MAP[ev.involved_kind])) return canReadWorkloads;
    if (ev.involved_kind === 'Namespace') return canReadNamespaces;
    if (ev.involved_kind === 'Node') return canReadClusters;
    if (['PersistentVolumeClaim', 'Service', 'Ingress'].includes(ev.involved_kind)) return canReadResources;
    return false;
  };

  const columns: K8sColumn<K8sEventItem>[] = [
    {
      header: t('pods.eventColumns.type'), headClassName: 'w-[88px]',
      sortKey: 'type', sortValue: (ev) => ev.type,
      render: (ev) => <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} />,
    },
    {
      header: t('pods.eventColumns.namespace'), headClassName: 'w-[128px]', cellClassName: 'overflow-hidden',
      sortKey: 'namespace', sortValue: (ev) => ev.namespace || '',
      render: (ev) => ev.namespace
        ? <TruncatedBadge variant="secondary" text={ev.namespace} className="font-mono text-[11px] font-normal" />
        : <Badge variant="outline" className="text-[10px]">Cluster</Badge>,
    },
    {
      header: t('pods.eventColumns.reason'), headClassName: 'w-[250px]', cellClassName: 'overflow-hidden',
      sortKey: 'involved_kind', sortValue: (ev) => `${ev.involved_kind}/${ev.involved_name}`,
      render: (ev) => (
        <div className="min-w-0 space-y-1">
          <div className="truncate font-mono text-xs font-semibold">{ev.reason}</div>
          <div className="flex items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
            <Badge variant="outline" className="shrink-0 font-mono text-[10px]">{ev.involved_kind}</Badge>
            {canJump(ev) ? (
              <button type="button" onClick={() => handleJump(ev)} className="inline-flex min-w-0 items-center gap-1 truncate text-primary hover:underline">
                <span className="truncate">{ev.involved_name}</span>
                <ExternalLink className="h-3 w-3 shrink-0" />
              </button>
            ) : (
              <span className="truncate">{ev.involved_name}</span>
            )}
          </div>
        </div>
      ),
    },
    {
      header: t('pods.eventColumns.message'), headClassName: 'w-[320px]', cellClassName: 'text-xs leading-relaxed whitespace-normal',
      render: (ev) => ev.message,
    },
    {
      header: t('pods.eventColumns.count'), headClassName: 'w-[72px]', cellClassName: 'whitespace-nowrap font-mono text-xs',
      sortKey: 'count', sortValue: (ev) => ev.count,
      render: (ev) => `×${ev.count}`,
    },
    {
      header: t('pods.eventColumns.source'), headClassName: 'w-[132px]', cellClassName: 'truncate font-mono text-xs text-muted-foreground',
      render: (ev) => ev.source || '—',
    },
    {
      header: t('pods.eventColumns.firstSeen', { defaultValue: 'First' }), headClassName: 'w-[148px]', cellClassName: 'whitespace-nowrap font-mono text-xs text-muted-foreground tabular-nums',
      sortKey: 'first_seen', sortValue: (ev) => ev.first_seen || '',
      render: (ev) => formatDateTime(ev.first_seen),
    },
    {
      header: t('pods.eventColumns.lastSeen'), headClassName: 'w-[148px]', cellClassName: 'whitespace-nowrap font-mono text-xs text-muted-foreground tabular-nums',
      sortKey: 'last_seen', sortValue: (ev) => ev.last_seen || '',
      render: (ev) => formatDateTime(ev.last_seen),
    },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('eventsCenter.title', { defaultValue: 'Cluster Events Center' })}
        description={t('eventsCenter.subtitle', { defaultValue: 'Cross-namespace and cross-resource Kubernetes events with kind filtering and direct resource drill-down.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} />
            <ClusterNamespaceSelector
              clusters={clusters}
              namespaces={namespaces}
              selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace}
              namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void refetch()}
              refreshing={loading}
            />
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput
              value={search}
              onChange={(v) => { setSearch(v); setPage(1); }}
              placeholder={t('pods.eventsSearchPlaceholder')}
              className="min-w-[220px] flex-1"
            />
            <SelectFilter
              value={kindFilter}
              onChange={(v) => { setKindFilter(v); setPage(1); }}
              ariaLabel={t('pods.events.filterInvolvedKind', { defaultValue: 'Filter by resource kind' })}
              width="w-44"
              options={[
                { value: 'all', label: t('pods.events.allInvolvedKinds', { defaultValue: 'All Kinds' }) },
                ...EVENT_KINDS.map((k) => ({ value: k, label: k })),
              ]}
            />
            <SelectFilter
              value={typeFilter}
              onChange={(v) => { setTypeFilter(v); setPage(1); }}
              ariaLabel={t('pods.eventColumns.type')}
              width="w-36"
              options={[
                { value: 'all', label: t('pods.allEventTypes') },
                { value: 'Warning', label: t('pods.eventTypes.warning') },
                { value: 'Normal', label: t('pods.eventTypes.normal') },
              ]}
            />
            {(typeFilter !== 'all' || kindFilter !== 'all' || search) && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-9 text-xs"
                onClick={() => { setTypeFilter('all'); setKindFilter('all'); setSearch(''); setPage(1); }}
              >
                {t('rbac.clear')}
              </Button>
            )}
          </div>

          <K8sDataTable
            columns={columns}
            items={items}
            rowKey={(ev) => `${ev.namespace}/${ev.name}:${ev.last_seen}:${ev.reason}`}
            loading={loading}
            minWidth="min-w-[1286px] table-fixed"
            dimOnLoading
            sort={sort}
            onSortChange={(next) => { setSort(next); setPage(1); }}
            emptyIcon={<Activity className="h-6 w-6 text-muted-foreground" />}
            emptyTitle={t('pods.emptyEventsTitle')}
            emptyDescription={t('pods.emptyEventsDescription')}
          />

          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={setPage}
              onPageSizeChange={(n) => { setPageSize(n); setPage(1); }}
              className="bg-background px-5"
            />
          )}
        </Card>
      )}

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={selectedClusterId}
        namespace={inspectPod?.namespace ?? ''}
        podName={inspectPod?.name ?? ''}
        initialTab="info"
        onOpenChange={(o) => { if (!o) setInspectPod(null); }}
      />
      <NodeDetailSheet
        open={Boolean(inspectNode)}
        clusterId={selectedClusterId}
        nodeName={inspectNode}
        onOpenChange={(o) => { if (!o) setInspectNode(null); }}
      />
      <NamespaceDetailSheet
        open={Boolean(inspectNamespace)}
        clusterId={selectedClusterId}
        namespaceName={inspectNamespace}
        onOpenChange={(o) => { if (!o) setInspectNamespace(null); }}
        onNavigate={(path) => navigate(path)}
      />
      <WorkloadDetailSheet
        open={Boolean(inspectWorkload)}
        clusterId={selectedClusterId}
        namespace={inspectWorkload?.namespace ?? ''}
        kind={inspectWorkload?.kind ?? 'deployments'}
        workloadName={inspectWorkload?.name ?? ''}
        onOpenChange={(o) => { if (!o) setInspectWorkload(null); }}
        onOpenPodLogs={(podName) => {
          if (inspectWorkload) setInspectPod({ name: podName, namespace: inspectWorkload.namespace });
        }}
      />
    </div>
  );
}

export default ClusterEventsPage;
