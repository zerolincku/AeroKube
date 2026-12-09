import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';
import type { PaginatedResult } from '@/api/types';
import { buildPaginationTokens, type PaginationToken } from '@/lib/pagination';

export type UseDataTableOptions<T> = {
  rows?: readonly T[];
  loadPage?: (page: number, pageSize: number) => Promise<PaginatedResult<T>>;
  queryKey?: string;
  onLoadError?: (error: unknown) => void;
  initialPageSize?: number;
  pageSizeOptions?: number[];
  maxVisiblePages?: number;
};

type RemotePageState<T> = PaginatedResult<T> & { page: number; pageSize: number; queryKey: string };

export type UseDataTableResult<T> = {
  pagedRows: T[];
  totalItems: number;
  totalPages: number;
  currentPage: number;
  pageSize: number;
  pageSizeValue: string;
  pageSizeOptions: number[];
  startItem: number;
  endItem: number;
  paginationTokens: PaginationToken[];
  isLoading: boolean;
  isRefreshing: boolean;
  loadError: unknown | null;
  reload: (options?: { silent?: boolean }) => void;
  setPage: (page: number) => void;
  setPageSizeValue: (value: string) => void;
  resetPage: () => void;
};

export function useDataTable<T>({
  rows = [], loadPage, queryKey = '', onLoadError,
  initialPageSize = 10, pageSizeOptions = [10, 25, 50, 100], maxVisiblePages = 5,
}: UseDataTableOptions<T>): UseDataTableResult<T> {
  const [pageState, setPageState] = useState({ page: 1, queryKey });
  const [pageSizeValue, setPageSizeValue] = useState(String(initialPageSize));
  const [remotePage, setRemotePage] = useState<RemotePageState<T> | null>(null);
  const [isLoading, setIsLoading] = useState(loadPage !== undefined);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [loadError, setLoadError] = useState<unknown | null>(null);
  const [reloadReq, setReloadReq] = useState({ sequence: 0, silent: false });
  const requestSeq = useRef(0);
  const loadRemote = useEffectEvent((p: number, s: number) => (loadPage ? loadPage(p, s) : Promise.resolve(null)));
  const notifyErr = useEffectEvent((err: unknown) => onLoadError?.(err));

  const parsed = Number.parseInt(pageSizeValue, 10);
  const pageSize = Math.max(1, (Number.isFinite(parsed) && parsed > 0 ? parsed : initialPageSize) || 1);
  const isRemote = loadPage !== undefined;
  const currentPage = pageState.queryKey === queryKey ? pageState.page : 1;
  const remoteMatches = remotePage?.queryKey === queryKey && remotePage.pageSize === pageSize;
  const totalItems = isRemote ? (remoteMatches ? remotePage.total : 0) : rows.length;
  const totalPages = Math.max(1, Math.ceil(totalItems / pageSize));
  const safePage = Math.min(currentPage, totalPages);
  const startIndex = (safePage - 1) * pageSize;
  const pagedRows = isRemote
    ? (remoteMatches && remotePage.page === currentPage ? remotePage.items : [])
    : rows.slice(startIndex, startIndex + pageSize);
  const canRefreshSilently = reloadReq.silent && remoteMatches && remotePage?.page === currentPage;

  useEffect(() => {
    if (!isRemote) return;
    let active = true;
    const seq = ++requestSeq.current;
    queueMicrotask(() => {
      if (!active) return;
      void (async () => {
        if (canRefreshSilently) setIsRefreshing(true);
        else { setIsLoading(true); setLoadError(null); }
        try {
          const result = await loadRemote(currentPage, pageSize);
          if (!active || seq !== requestSeq.current || !result) return;
          const lastPage = Math.max(1, Math.ceil(result.total / pageSize));
          if (currentPage > lastPage) return setPageState({ page: lastPage, queryKey });
          setRemotePage({ ...result, page: currentPage, pageSize, queryKey });
          setLoadError(null);
          setPageState({ page: currentPage, queryKey });
        } catch (err) {
          if (!active || seq !== requestSeq.current) return;
          if (!canRefreshSilently) setLoadError(err);
          notifyErr(err);
        } finally {
          if (active && seq === requestSeq.current) { setIsLoading(false); setIsRefreshing(false); }
        }
      })();
    });
    return () => { active = false; requestSeq.current += 1; };
  }, [canRefreshSilently, currentPage, isRemote, pageSize, queryKey, reloadReq.sequence]);

  const reload = useCallback((options?: { silent?: boolean }) => {
    if (isRemote) setReloadReq((c) => ({ sequence: c.sequence + 1, silent: options?.silent === true }));
  }, [isRemote]);

  return {
    pagedRows, totalItems, totalPages, currentPage: safePage, pageSize, pageSizeValue, pageSizeOptions,
    startItem: totalItems === 0 ? 0 : startIndex + 1,
    endItem: Math.min(startIndex + pageSize, totalItems),
    paginationTokens: buildPaginationTokens(safePage, totalPages, maxVisiblePages),
    isLoading: isRemote && isLoading,
    isRefreshing: isRemote && isRefreshing,
    loadError: isRemote ? loadError : null,
    reload,
    setPage: (p) => { if (p >= 1 && p <= totalPages) setPageState({ page: p, queryKey }); },
    setPageSizeValue: (v) => { setPageSizeValue(v); setPageState({ page: 1, queryKey }); },
    resetPage: () => setPageState({ page: 1, queryKey }),
  };
}
