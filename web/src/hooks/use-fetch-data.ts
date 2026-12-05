import { type SetStateAction, useCallback, useEffect, useRef, useState } from 'react';

type FetchDataRequestKey = string | number | boolean | null | undefined;

type UseFetchDataOptions = {
  requestKey?: FetchDataRequestKey;
};

const toError = (error: unknown): Error =>
  error instanceof Error ? error : new Error(String(error));

export function useFetchData<T>(
  fetcher: () => Promise<T>,
  options: UseFetchDataOptions = {},
) {
  const { requestKey } = options;
  const requestSequence = useRef(0);
  const fetcherRef = useRef(fetcher);
  const [data, setData] = useState<T>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    fetcherRef.current = fetcher;
  });

  const execute = useCallback(async () => {
    const sequence = ++requestSequence.current;
    setLoading(true);
    setError(null);

    try {
      const result = await fetcherRef.current();
      if (sequence === requestSequence.current) {
        setData(result);
      }
    } catch (fetchError) {
      if (sequence === requestSequence.current) {
        setError(toError(fetchError));
      }
    } finally {
      if (sequence === requestSequence.current) {
        setLoading(false);
      }
    }
  }, []);

  // 写操作后立即局部更新列表状态，并递增请求序号防止先发未决的旧列表响应覆盖新状态
  const mutate = useCallback((updater: SetStateAction<T | undefined>) => {
    requestSequence.current += 1;
    setData(updater);
  }, []);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (active) void execute();
    });

    return () => {
      active = false;
      requestSequence.current += 1;
    };
  }, [execute, requestKey]);

  return {
    data,
    loading,
    isRefreshing: loading && data !== undefined,
    error,
    refetch: execute,
    mutate,
  };
}
