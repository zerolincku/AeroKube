import type { StateCreator } from 'zustand';
import { identityUser, type AuthSession } from '@/api/modules/auth';
import { apiClient } from '@/api/client';
import { rbac, type Identity } from '@/api/modules/rbac';
import { clearAccessToken, getAccessToken, setAccessToken } from '@/auth/session';

export type User = AuthSession['user'];
export interface AuthSlice {
  isAuthenticated: boolean;
  authReady: boolean;
  authError: string;
  identity: Identity | null;
  currentUser: User | null;
  setSession: (session: AuthSession) => void;
  logout: () => Promise<void>;
  handleUnauthorized: () => void;
  syncAuthFromStorage: () => Promise<void>;
  updateUser: (data: Partial<User>) => void;
}
let generation = 0;
let verifiedToken: string | null = null;
export const createAuthSlice: StateCreator<AuthSlice, [], [], AuthSlice> = (set, get) => ({
  isAuthenticated: false,
  authReady: false,
  authError: '',
  identity: null,
  currentUser: null,
  setSession: (session) => {
    generation++;
    setAccessToken(session.accessToken);
    verifiedToken = session.accessToken;
    set({
      isAuthenticated: true,
      authReady: true,
      authError: '',
      identity: session.identity,
      currentUser: session.user,
    });
  },
  logout: async () => {
    const token = getAccessToken();
    await apiClient.post('/auth/logout', undefined, { skipGlobalError: true });
    if (token === getAccessToken()) get().handleUnauthorized();
  },
  handleUnauthorized: () => {
    generation++;
    clearAccessToken();
    verifiedToken = null;
    set({
      isAuthenticated: false,
      authReady: true,
      authError: '',
      identity: null,
      currentUser: null,
    });
  },
  syncAuthFromStorage: async () => {
    const token = getAccessToken();
    const current = ++generation;
    if (!token) {
      verifiedToken = null;
      set({
        isAuthenticated: false,
        authReady: true,
        authError: '',
        identity: null,
        currentUser: null,
      });
      return;
    }
    if (token !== verifiedToken)
      set({ isAuthenticated: false, authReady: false, identity: null, currentUser: null });
    try {
      const identity = await rbac.me();
      if (generation !== current || token !== getAccessToken()) return;
      verifiedToken = token;
      set({
        isAuthenticated: true,
        authReady: true,
        authError: '',
        identity,
        currentUser: identityUser(identity),
      });
    } catch (error) {
      if (generation !== current || token !== getAccessToken()) return;
      set({
        isAuthenticated: false,
        authReady: true,
        identity: null,
        currentUser: null,
        authError: error instanceof Error ? error.message : 'Session verification failed',
      });
    }
  },
  updateUser: (data) =>
    set((state) => ({ currentUser: state.currentUser ? { ...state.currentUser, ...data } : null })),
});
