import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useStore } from '../useStore';
import { getAccessToken, setAccessToken } from '@/auth/session';
import { rbac } from '@/api/modules/rbac';
import { apiClient } from '@/api/client';
import { identity } from '@/test/rbac-fixtures';
import { identityUser } from '@/api/modules/auth';

beforeEach(() => {
  vi.restoreAllMocks();
  useStore.getState().handleUnauthorized();
});
describe('server-verified authorization', () => {
  it('restores identity from the backend, not cached permissions', async () => {
    setAccessToken('opaque-token');
    vi.spyOn(rbac, 'me').mockResolvedValue(identity);
    await useStore.getState().syncAuthFromStorage();
    expect(useStore.getState().identity).toEqual(identity);
    expect(useStore.getState().currentUser?.name).toBe('Operator');
    expect(JSON.parse(localStorage.getItem('aero-kube-ui')!).state.identity).toBeUndefined();
  });
  it('fails closed on network error while allowing a retry', async () => {
    setAccessToken('opaque-token');
    vi.spyOn(rbac, 'me').mockRejectedValue(new Error('offline'));
    await useStore.getState().syncAuthFromStorage();
    expect(useStore.getState().isAuthenticated).toBe(false);
    expect(useStore.getState().authError).toBe('offline');
    expect(getAccessToken()).toBe('opaque-token');
  });
  it('does not restore a stale identity after logout', async () => {
    let resolve!: (value: typeof identity) => void;
    setAccessToken('old');
    vi.spyOn(rbac, 'me').mockReturnValue(
      new Promise((done) => {
        resolve = done;
      })
    );
    const pending = useStore.getState().syncAuthFromStorage();
    useStore.getState().handleUnauthorized();
    resolve(identity);
    await pending;
    expect(useStore.getState().identity).toBeNull();
    expect(getAccessToken()).toBeNull();
  });
  it('revokes the backend session before clearing local state', async () => {
    useStore
      .getState()
      .setSession({ accessToken: 'opaque-token', identity, user: identityUser(identity) });
    const revoke = vi.spyOn(apiClient, 'post').mockResolvedValue({ logged_out: true });
    await useStore.getState().logout();
    expect(revoke).toHaveBeenCalledWith('/auth/logout', undefined, { skipGlobalError: true });
    expect(getAccessToken()).toBeNull();
  });
  it('retains the session if logout fails', async () => {
    useStore
      .getState()
      .setSession({ accessToken: 'opaque-token', identity, user: identityUser(identity) });
    vi.spyOn(apiClient, 'post').mockRejectedValue(new Error('offline'));
    await expect(useStore.getState().logout()).rejects.toThrow('offline');
    expect(getAccessToken()).toBe('opaque-token');
  });
  it('hides previous identity while another tab changes accounts', async () => {
    useStore.getState().setSession({ accessToken: 'old', identity, user: identityUser(identity) });
    let resolve!: (value: typeof identity) => void;
    vi.spyOn(rbac, 'me').mockReturnValue(
      new Promise((done) => {
        resolve = done;
      })
    );
    setAccessToken('new');
    const pending = useStore.getState().syncAuthFromStorage();
    expect(useStore.getState().identity).toBeNull();
    expect(useStore.getState().authReady).toBe(false);
    resolve({ ...identity, user: { ...identity.user, username: 'another' } });
    await pending;
    expect(useStore.getState().identity?.user.username).toBe('another');
  });
});
