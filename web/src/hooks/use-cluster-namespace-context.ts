import { useCallback, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';

export const ALL_NAMESPACES = '_all';

export function useClusterNamespaceContext() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [clustersLoaded, setClustersLoaded] = useState(false);
  const [namespaces, setNamespaces] = useState<ClusterNamespace[]>([]);
  const [namespacesLoading, setNamespacesLoading] = useState(false);

  const selectedClusterId = searchParams.get('cluster') ?? '';
  const selectedNamespace = searchParams.get('namespace') ?? '';

  useEffect(() => {
    let active = true;
    clustersApi
      .list({ page: 1, page_size: 100 })
      .then((res) => {
        if (!active) return;
        const enabledClusters = res.items.filter((c) => c.enabled);
        setClusters(enabledClusters);
        setClustersLoaded(true);
        if (!searchParams.get('cluster') && enabledClusters.length > 0) {
          const preferred =
            enabledClusters.find((c) => c.status === 'ready') || enabledClusters[0];
          const next = new URLSearchParams(searchParams);
          next.set('cluster', preferred.id);
          setSearchParams(next, { replace: true });
        }
      })
      .catch(() => {
        if (!active) return;
        setClusters([]);
        setClustersLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [searchParams, setSearchParams]);

  useEffect(() => {
    if (!selectedClusterId) {
      return;
    }
    let active = true;
    queueMicrotask(() => {
      if (active) setNamespacesLoading(true);
    });
    namespacesApi
      .list(selectedClusterId, { page: 1, page_size: 200 })
      .then((res) => {
        if (!active) return;
        setNamespaces(res.items);
        setNamespacesLoading(false);
        const curNs = searchParams.get('namespace');
        const exists = curNs === ALL_NAMESPACES || res.items.some((item) => item.name === curNs);
        if (!curNs || !exists) {
          const next = new URLSearchParams(searchParams);
          next.set('cluster', selectedClusterId);
          next.set('namespace', ALL_NAMESPACES);
          setSearchParams(next, { replace: true });
        }
      })
      .catch(() => {
        if (!active) return;
        setNamespaces([]);
        setNamespacesLoading(false);
      });
    return () => {
      active = false;
    };
  }, [selectedClusterId, searchParams, setSearchParams]);

  const setClusterId = useCallback(
    (clusterId: string) => {
      const next = new URLSearchParams(searchParams);
      next.set('cluster', clusterId);
      next.delete('namespace');
      setSearchParams(next);
    },
    [searchParams, setSearchParams],
  );

  const setNamespace = useCallback(
    (namespace: string) => {
      const next = new URLSearchParams(searchParams);
      if (selectedClusterId) next.set('cluster', selectedClusterId);
      next.set('namespace', namespace);
      setSearchParams(next);
    },
    [searchParams, selectedClusterId, setSearchParams],
  );

  return {
    clusters,
    clustersLoaded,
    namespaces,
    namespacesLoading,
    selectedClusterId,
    selectedNamespace,
    setClusterId,
    setNamespace,
  };
}
