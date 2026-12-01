import { apiClient } from '@/api/client';
import type { Identity } from './rbac';

export type AuthUser = {
  id: string;
  name: string;
  email: string;
  role: string;
  status: 'Active' | 'Inactive';
};
export type AuthSession = { accessToken: string; user: AuthUser; identity: Identity };
export type LoginPayload = { username: string; password: string };
export const identityUser = (identity: Identity): AuthUser => ({
  id: identity.user.id,
  name: identity.user.display_name || identity.user.username,
  email: '',
  role: identity.roles.map((role) => role.name).join(', '),
  status: identity.user.enabled ? 'Active' : 'Inactive',
});
export async function issueWsTicket(): Promise<string> {
  const res = await apiClient.post<{ ticket: string; expires_in: number }>(
    '/auth/ws-ticket',
    undefined,
    { skipGlobalError: true },
  );
  return res.ticket;
}

export async function loginWithPassword(payload: LoginPayload): Promise<AuthSession> {
  const session = await apiClient.post<{ access_token: string }>('/auth/login', payload, {
    skipAuth: true,
    skipGlobalError: true,
  });
  const identity = await apiClient.get<Identity>('/auth/me', {
    skipAuth: true,
    skipGlobalError: true,
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  return { accessToken: session.access_token, user: identityUser(identity), identity };
}
