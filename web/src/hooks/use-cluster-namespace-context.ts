import { useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { useStore } from '@/store/useStore';

export const ALL_NAMESPACES = '_all';

const CONTEXT_CACHE_TTL_MS = 15_000;

interface CacheEntry<T> {
  data: T;
  expiresAt: number;
}

let clustersCache: CacheEntry<Cluster[]> | null = null;
let clustersInFlight: Promise<Cluster[]> | null = null;
const namespacesCache = new Map<string, CacheEntry<ClusterNamespace[]>>();
const namespacesInFlight = new Map<string, Promise<ClusterNamespace[]>>();

function isTestEnv() {
  return import.meta.env.MODE === 'test';
}

export function invalidateClusterContextCache(clusterId?: string) {
  clustersCache = null;
  if (clusterId) {
    namespacesCache.delete(clusterId);
  } else {
    namespacesCache.clear();
  }
}

async function fetchEnabledClusters(): Promise<Cluster[]> {
  if (!isTestEnv() && clustersCache && clustersCache.expiresAt > Date.now()) {
    return clustersCache.data;
  }
  if (!isTestEnv() && clustersInFlight) {
    return clustersInFlight;
  }
  const req = clustersApi
    .list({ page: 1, page_size: 100 })
    .then((res) => {
      const enabled = res.items.filter((c) => c.enabled);
      if (!isTestEnv()) {
        clustersCache = { data: enabled, expiresAt: Date.now() + CONTEXT_CACHE_TTL_MS };
      }
      return enabled;
    })
    .finally(() => {
      clustersInFlight = null;
    });
  if (!isTestEnv()) {
    clustersInFlight = req;
  }
  return req;
}

async function fetchClusterNamespaces(clusterId: string): Promise<ClusterNamespace[]> {
  const cached = namespacesCache.get(clusterId);
  if (!isTestEnv() && cached && cached.expiresAt > Date.now()) {
    return cached.data;
  }
  const inflight = namespacesInFlight.get(clusterId);
  if (!isTestEnv() && inflight) {
    return inflight;
  }
  const req = namespacesApi
    .list(clusterId, { page: 1, page_size: 200 })
    .then((res) => {
      if (!isTestEnv()) {
        namespacesCache.set(clusterId, {
          data: res.items,
          expiresAt: Date.now() + CONTEXT_CACHE_TTL_MS,
        });
      }
      return res.items;
    })
    .finally(() => {
      namespacesInFlight.delete(clusterId);
    });
  if (!isTestEnv()) {
    namespacesInFlight.set(clusterId, req);
  }
  return req;
}

export function useClusterNamespaceContext() {
  const [searchParams, setSearchParams] = useSearchParams();
  const activeClusterId = useStore((s) => s.activeClusterId);
  const activeNamespace = useStore((s) => s.activeNamespace);
  const setActiveClusterContext = useStore((s) => s.setActiveClusterContext);

  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [clustersLoaded, setClustersLoaded] = useState(false);
  const [namespaces, setNamespaces] = useState<ClusterNamespace[]>([]);
  const [namespacesLoading, setNamespacesLoading] = useState(false);

  const searchParamsRef = useRef(searchParams);
  const rememberedRef = useRef({ clusterId: activeClusterId, namespace: activeNamespace });
  useEffect(() => {
    searchParamsRef.current = searchParams;
  }, [searchParams]);
  useEffect(() => {
    rememberedRef.current = { clusterId: activeClusterId, namespace: activeNamespace };
  }, [activeClusterId, activeNamespace]);

  const urlCluster = searchParams.get('cluster') ?? '';
  const urlNamespace = searchParams.get('namespace') ?? '';
  const selectedClusterId = urlCluster || activeClusterId;
  const selectedNamespace = urlNamespace || activeNamespace || ALL_NAMESPACES;

  useEffect(() => {
    let active = true;
    fetchEnabledClusters()
      .then((enabledClusters) => {
        if (!active) return;
        setClusters(enabledClusters);
        setClustersLoaded(true);

        if (enabledClusters.length === 0) {
          return;
        }
        const curParams = searchParamsRef.current;
        const { clusterId: memCluster, namespace: memNs } = rememberedRef.current;
        const explicitCluster = curParams.get('cluster') ?? '';
        const explicitExists = enabledClusters.some((c) => c.id === explicitCluster);
        if (explicitCluster && explicitExists) {
          setActiveClusterContext(explicitCluster, curParams.get('namespace') || undefined);
          return;
        }
        const remembered = enabledClusters.find((c) => c.id === memCluster);
        const preferred =
          remembered ||
          enabledClusters.find((c) => c.status === 'ready') ||
          enabledClusters[0];
        const next = new URLSearchParams(curParams);
        next.set('cluster', preferred.id);
        const targetNs =
          curParams.get('namespace') ||
          (remembered ? memNs || ALL_NAMESPACES : ALL_NAMESPACES);
        next.set('namespace', targetNs);
        setActiveClusterContext(preferred.id, targetNs);
        setSearchParams(next, { replace: true });
      })
      .catch(() => {
        if (!active) return;
        setClusters([]);
        setClustersLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [setActiveClusterContext, setSearchParams]);

  useEffect(() => {
    if (!selectedClusterId) {
      return;
    }
    let active = true;
    queueMicrotask(() => {
      if (active) setNamespacesLoading(true);
    });
    fetchClusterNamespaces(selectedClusterId)
      .then((nsItems) => {
        if (!active) return;
        setNamespaces(nsItems);
        setNamespacesLoading(false);
        const curParams = searchParamsRef.current;
        const rawNs =
          curParams.get('namespace') || rememberedRef.current.namespace || ALL_NAMESPACES;
        const exists = rawNs === ALL_NAMESPACES || nsItems.some((item) => item.name === rawNs);
        const resolvedNs = exists ? rawNs : ALL_NAMESPACES;
        if (curParams.get('namespace') !== resolvedNs || curParams.get('cluster') !== selectedClusterId) {
          const next = new URLSearchParams(curParams);
          next.set('cluster', selectedClusterId);
          next.set('namespace', resolvedNs);
          setSearchParams(next, { replace: true });
        }
        setActiveClusterContext(selectedClusterId, resolvedNs);
      })
      .catch(() => {
        if (!active) return;
        setNamespaces([]);
        setNamespacesLoading(false);
      });
    return () => {
      active = false;
    };
  }, [selectedClusterId, setActiveClusterContext, setSearchParams]);

  const setClusterId = useCallback(
    (clusterId: string) => {
      const next = new URLSearchParams(searchParamsRef.current);
      next.set('cluster', clusterId);
      next.set('namespace', ALL_NAMESPACES);
      setActiveClusterContext(clusterId, ALL_NAMESPACES);
      setSearchParams(next);
    },
    [setActiveClusterContext, setSearchParams],
  );

  const setNamespace = useCallback(
    (namespace: string) => {
      const next = new URLSearchParams(searchParamsRef.current);
      if (selectedClusterId) next.set('cluster', selectedClusterId);
      next.set('namespace', namespace);
      if (selectedClusterId) {
        setActiveClusterContext(selectedClusterId, namespace);
      }
      setSearchParams(next);
    },
    [selectedClusterId, setActiveClusterContext, setSearchParams],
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
