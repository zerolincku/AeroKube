import { afterEach, describe, expect, it, vi } from 'vitest';

const handleUnauthorizedSessionMock = vi.fn();

vi.mock('@/auth/session', () => ({
  getAccessToken: () => 'test-token',
  handleUnauthorizedSession: () => handleUnauthorizedSessionMock(),
}));

vi.mock('@/config/env', () => ({
  ENV: {
    API_BASE_URL: 'https://api.example.test/v1/',
  },
}));

import { streamAIRunEvents } from './ai';

describe('streamAIRunEvents', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    handleUnauthorizedSessionMock.mockReset();
  });

  it('uses ENV.API_BASE_URL and invokes handleUnauthorizedSession on 401', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: false,
      status: 401,
      body: null,
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(streamAIRunEvents('run-1', 5, () => {})).rejects.toThrow('401');
    expect(fetchMock).toHaveBeenCalledWith(
      'https://api.example.test/v1/ai/runs/run-1/events?after_seq=5',
      expect.objectContaining({
        method: 'GET',
        headers: { Authorization: 'Bearer test-token' },
      }),
    );
    expect(handleUnauthorizedSessionMock).toHaveBeenCalledTimes(1);
  });

  it('cancels the stream reader in finally when read throws', async () => {
    const cancelMock = vi.fn().mockResolvedValue(undefined);
    const readMock = vi.fn().mockRejectedValue(new Error('network drop'));

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        status: 200,
        body: {
          getReader: () => ({
            read: readMock,
            cancel: cancelMock,
          }),
        },
      }),
    );

    await expect(streamAIRunEvents('run-2', 0, () => {})).rejects.toThrow('network drop');
    expect(cancelMock).toHaveBeenCalledTimes(1);
  });
});
