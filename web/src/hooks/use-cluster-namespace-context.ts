import { useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { useStore } from '@/store/useStore';

export const ALL_NAMESPACES = '_all';
const CACHE_TTL_MS = 15_000;

interface CacheEntry<T> { data: T; expiresAt: number; }
let clustersCache: CacheEntry<Cluster[]> | null = null;
let clustersInFlight: Promise<Cluster[]> | null = null;
const nsCache = new Map<string, CacheEntry<ClusterNamespace[]>>();
const nsInFlight = new Map<string, Promise<ClusterNamespace[]>>();
const isTest = () => import.meta.env.MODE === 'test';

export function invalidateClusterContextCache(clusterId?: string) {
  clustersCache = null;
  if (clusterId) nsCache.delete(clusterId);
  else nsCache.clear();
}

async function fetchEnabledClusters(): Promise<Cluster[]> {
  if (!isTest() && clustersCache && clustersCache.expiresAt > Date.now()) return clustersCache.data;
  if (!isTest() && clustersInFlight) return clustersInFlight;
  const req = clustersApi.list({ page: 1, page_size: 100 }).then((res) => {
    const enabled = res.items.filter((c) => c.enabled);
    if (!isTest()) clustersCache = { data: enabled, expiresAt: Date.now() + CACHE_TTL_MS };
    return enabled;
  }).finally(() => { clustersInFlight = null; });
  if (!isTest()) clustersInFlight = req;
  return req;
}

async function fetchClusterNamespaces(clusterId: string): Promise<ClusterNamespace[]> {
  const cached = nsCache.get(clusterId);
  if (!isTest() && cached && cached.expiresAt > Date.now()) return cached.data;
  const inflight = nsInFlight.get(clusterId);
  if (!isTest() && inflight) return inflight;
  const req = namespacesApi.list(clusterId, { page: 1, page_size: 200 }).then((res) => {
    if (!isTest()) nsCache.set(clusterId, { data: res.items, expiresAt: Date.now() + CACHE_TTL_MS });
    return res.items;
  }).finally(() => { nsInFlight.delete(clusterId); });
  if (!isTest()) nsInFlight.set(clusterId, req);
  return req;
}

export function useClusterNamespaceContext(options?: { loadNamespaces?: boolean }) {
  const loadNamespaces = options?.loadNamespaces ?? true;
  const [searchParams, setSearchParams] = useSearchParams();
  const activeClusterId = useStore((s) => s.activeClusterId);
  const activeNamespace = useStore((s) => s.activeNamespace);
  const setActiveClusterContext = useStore((s) => s.setActiveClusterContext);

  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [clustersLoaded, setClustersLoaded] = useState(false);
  const [clustersError, setClustersError] = useState<string | null>(null);
  const [namespaces, setNamespaces] = useState<ClusterNamespace[]>([]);
  const [namespacesLoading, setNamespacesLoading] = useState(false);

  const searchParamsRef = useRef(searchParams);
  const rememberedRef = useRef({ clusterId: activeClusterId, namespace: activeNamespace });
  useEffect(() => { searchParamsRef.current = searchParams; }, [searchParams]);
  useEffect(() => { rememberedRef.current = { clusterId: activeClusterId, namespace: activeNamespace }; }, [activeClusterId, activeNamespace]);

  const selectedClusterId = searchParams.get('cluster') || activeClusterId;
  const selectedNamespace = searchParams.get('namespace') || activeNamespace || ALL_NAMESPACES;

  useEffect(() => {
    let active = true;
    fetchEnabledClusters()
      .then((enabled) => {
        if (!active) return;
        setClusters(enabled);
        setClustersError(null);
        setClustersLoaded(true);
        if (!enabled.length) return;
        const cur = searchParamsRef.current;
        const { clusterId: memCluster, namespace: memNs } = rememberedRef.current;
        const explicit = cur.get('cluster') ?? '';
        if (explicit && enabled.some((c) => c.id === explicit)) {
          setActiveClusterContext(explicit, cur.get('namespace') || undefined);
          return;
        }
        const remembered = enabled.find((c) => c.id === memCluster);
        const preferred = remembered || enabled.find((c) => c.status === 'ready') || enabled[0];
        const targetNs = cur.get('namespace') || (remembered ? memNs || ALL_NAMESPACES : ALL_NAMESPACES);
        const next = new URLSearchParams(cur);
        next.set('cluster', preferred.id);
        if (loadNamespaces || cur.get('namespace')) {
          next.set('namespace', targetNs);
        }
        setActiveClusterContext(preferred.id, targetNs);
        setSearchParams(next, { replace: true });
      })
      .catch((err) => {
        if (active) {
          setClusters([]);
          setClustersError(err instanceof Error ? err.message : String(err));
          setClustersLoaded(true);
        }
      });
    return () => { active = false; };
  }, [loadNamespaces, setActiveClusterContext, setSearchParams]);

  useEffect(() => {
    if (!loadNamespaces || !selectedClusterId) return;
    let active = true;
    queueMicrotask(() => { if (active) setNamespacesLoading(true); });
    fetchClusterNamespaces(selectedClusterId)
      .then((nsItems) => {
        if (!active) return;
        setNamespaces(nsItems);
        setNamespacesLoading(false);
        const cur = searchParamsRef.current;
        const rawNs = cur.get('namespace') || rememberedRef.current.namespace || ALL_NAMESPACES;
        const resolvedNs = rawNs === ALL_NAMESPACES || nsItems.some((it) => it.name === rawNs) ? rawNs : ALL_NAMESPACES;
        if (cur.get('namespace') !== resolvedNs || cur.get('cluster') !== selectedClusterId) {
          const next = new URLSearchParams(cur);
          next.set('cluster', selectedClusterId);
          next.set('namespace', resolvedNs);
          setSearchParams(next, { replace: true });
        }
        setActiveClusterContext(selectedClusterId, resolvedNs);
      })
      .catch(() => { if (active) { setNamespaces([]); setNamespacesLoading(false); } });
    return () => { active = false; };
  }, [loadNamespaces, selectedClusterId, setActiveClusterContext, setSearchParams]);

  const setClusterId = useCallback((clusterId: string) => {
    const next = new URLSearchParams(searchParamsRef.current);
    next.set('cluster', clusterId);
    if (loadNamespaces) next.set('namespace', ALL_NAMESPACES);
    setActiveClusterContext(clusterId, ALL_NAMESPACES);
    setSearchParams(next);
  }, [loadNamespaces, setActiveClusterContext, setSearchParams]);

  const setNamespace = useCallback((namespace: string) => {
    const next = new URLSearchParams(searchParamsRef.current);
    if (selectedClusterId) { next.set('cluster', selectedClusterId); setActiveClusterContext(selectedClusterId, namespace); }
    next.set('namespace', namespace);
    setSearchParams(next);
  }, [selectedClusterId, setActiveClusterContext, setSearchParams]);

  return {
    clusters,
    clustersLoaded,
    clustersError,
    namespaces,
    namespacesLoading,
    selectedClusterId,
    selectedNamespace,
    setClusterId,
    setNamespace,
  };
}
