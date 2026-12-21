import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { RefreshCw, Server } from 'lucide-react';
import type { Cluster } from '@/api/modules/clusters';
import type { ClusterNamespace } from '@/api/modules/namespaces';
import { ROUTE_PATHS } from '@/config/paths';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { useHasGlobalScopeBar } from './TopNavScopeContext';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/empty-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

export function ClusterNamespaceSelector({
  clusters, namespaces, selectedClusterId, selectedNamespace, namespacesLoading,
  onClusterChange, onNamespaceChange, onRefresh, refreshing,
}: {
  clusters: Cluster[]; namespaces: ClusterNamespace[]; selectedClusterId: string; selectedNamespace: string;
  namespacesLoading?: boolean; onClusterChange: (clusterId: string) => void;
  onNamespaceChange: (namespace: string) => void; onRefresh?: () => void; refreshing?: boolean;
}) {
  const { t } = useTranslation();
  const hasGlobalScopeBar = useHasGlobalScopeBar();
  if (hasGlobalScopeBar) {
    if (!onRefresh) return null;
    return (
      <Button variant="outline" size="sm" onClick={onRefresh} disabled={!selectedClusterId || !selectedNamespace || refreshing}>
        <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />{t('rbac.refresh')}
      </Button>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-2.5">
      <div className="w-52">
        <Select value={selectedClusterId} onValueChange={onClusterChange}>
          <SelectTrigger aria-label={t('namespaces.selectCluster')}><SelectValue placeholder={t('namespaces.selectCluster')} /></SelectTrigger>
          <SelectContent>
            {clusters.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} ({c.code})</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
      <div className="w-52">
        <Select value={selectedNamespace || ALL_NAMESPACES} onValueChange={onNamespaceChange} disabled={!selectedClusterId || namespacesLoading}>
          <SelectTrigger aria-label={t('workloads.selectNamespace')}><SelectValue placeholder={t('workloads.selectNamespace')} /></SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_NAMESPACES}>{t('workloads.allNamespaces')}</SelectItem>
            {namespaces.map((ns) => <SelectItem key={ns.name} value={ns.name}>{ns.name}{ns.display_name ? ` · ${ns.display_name}` : ''}</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
      {onRefresh && (
        <Button variant="outline" onClick={onRefresh} disabled={!selectedClusterId || !selectedNamespace || refreshing}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />{t('rbac.refresh')}
        </Button>
      )}
    </div>
  );
}

export function NoActiveClusterCard() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  return (
    <Card>
      <CardContent className="py-12">
        <EmptyState
          icon={<Server className="h-6 w-6 text-muted-foreground" />}
          title={t('namespaces.noClustersTitle')}
          description={t('namespaces.noClustersDesc')}
          action={{ label: t('namespaces.goClusters'), onClick: () => navigate(ROUTE_PATHS.CLUSTERS) }}
        />
      </CardContent>
    </Card>
  );
}
