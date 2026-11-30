import { useEffect, useState } from 'react';
import { apiClient } from '@/api/client';
import type { Query } from '@/api/modules/rbac';

export function useRemote<T>(url: string | null, params: Query = {}) {
  const [revision, setRevision] = useState(0);
  const serialized = JSON.stringify(params);
  const key = `${url}:${serialized}:${revision}`;
  const [result, setResult] = useState<{ key: string; data?: T; error?: Error }>({ key: '' });
  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    apiClient
      .get<T>(url, {
        params: JSON.parse(serialized),
        signal: controller.signal,
        skipGlobalError: true,
      })
      .then((data) => {
        if (!controller.signal.aborted) setResult({ key, data });
      })
      .catch((error: Error) => {
        if (!controller.signal.aborted) setResult({ key, error });
      });
    return () => controller.abort();
  }, [url, serialized, key]);
  return {
    data: result.key === key ? result.data : undefined,
    error: result.key === key ? result.error : undefined,
    loading: !!url && (result.key !== key || (!result.data && !result.error)),
    reload: () => setRevision((value) => value + 1),
  };
}
