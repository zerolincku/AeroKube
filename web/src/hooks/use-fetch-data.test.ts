import { act, renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useFetchData } from './use-fetch-data';

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
};

function createDeferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

describe('useFetchData', () => {
  it('keeps the latest request result when an older request resolves last', async () => {
    const first = createDeferred<string>();
    const second = createDeferred<string>();
    const fetcher = vi.fn<() => Promise<string>>()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);
    const { result, rerender } = renderHook(
      ({ requestKey }) => useFetchData(fetcher, { requestKey }),
      { initialProps: { requestKey: 'first' } },
    );

    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));
    rerender({ requestKey: 'second' });
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
    act(() => second.resolve('newest'));

    await waitFor(() => expect(result.current.data).toBe('newest'));
    act(() => first.resolve('stale'));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.data).toBe('newest');
  });

  it('normalizes rejected non-Error values', async () => {
    const fetcher = vi.fn(() => Promise.reject('request failed'));
    const { result } = renderHook(() => useFetchData(fetcher));

    await waitFor(() => expect(result.current.error).toBeInstanceOf(Error));

    expect(result.current.error?.message).toBe('request failed');
    expect(result.current.loading).toBe(false);
  });

  it('does not refetch on rerender when an inline fetcher is passed', async () => {
    const spy = vi.fn(async () => 'ok');
    const { result, rerender } = renderHook(
      ({ label }: { label: string }) => useFetchData(async () => {
        void label;
        return spy();
      }),
      { initialProps: { label: 'initial' } },
    );

    await waitFor(() => expect(result.current.data).toBe('ok'));
    rerender({ label: 'updated' });

    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('supports optimistic mutate while discarding older in-flight responses', async () => {
    const initial = createDeferred<string>();
    const refreshed = createDeferred<string>();
    const fetcher = vi.fn<() => Promise<string>>()
      .mockReturnValueOnce(initial.promise)
      .mockReturnValueOnce(refreshed.promise);

    const { result } = renderHook(() => useFetchData(fetcher));
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));

    act(() => {
      result.current.mutate('optimistic');
    });
    expect(result.current.data).toBe('optimistic');

    // 先前未完成的旧响应晚到时不应回写覆盖乐观更新结果
    act(() => {
      initial.resolve('stale-initial');
    });
    await waitFor(() => expect(result.current.data).toBe('optimistic'));

    act(() => {
      void result.current.refetch();
    });
    act(() => {
      refreshed.resolve('confirmed');
    });
    await waitFor(() => expect(result.current.data).toBe('confirmed'));
  });
});
