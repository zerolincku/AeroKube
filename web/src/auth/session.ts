export const ACCESS_TOKEN_STORAGE_KEY = 'aero-kube.access-token';
export const AUTH_UNAUTHORIZED_EVENT = 'app:auth-unauthorized';

export const getAccessToken = (): string | null => {
  if (typeof window === 'undefined') {
    return null;
  }
  return window.localStorage.getItem(ACCESS_TOKEN_STORAGE_KEY);
};

const decodeBase64Url = (input: string): string => {
  const base64 = input.replace(/-/g, '+').replace(/_/g, '/');
  const paddingLength = (4 - (base64.length % 4)) % 4;
  return atob(base64 + '='.repeat(paddingLength));
};

export const isTokenExpired = (token: string): boolean => {
  try {
    const parts = token.split('.');
    if (parts.length !== 3) return false;

    const payloadJson = decodeBase64Url(parts[1]);
    const payload = JSON.parse(payloadJson) as { exp?: unknown };

    if (typeof payload.exp === 'number') {
      return Date.now() >= payload.exp * 1000;
    }
    return false;
  } catch {
    return false;
  }
};

export const hasAccessToken = (): boolean => {
  const token = getAccessToken();
  if (!token) return false;
  if (isTokenExpired(token)) {
    clearAccessToken();
    return false;
  }
  return true;
};

export const setAccessToken = (token: string): void => {
  if (typeof window === 'undefined') {
    return;
  }
  window.localStorage.setItem(ACCESS_TOKEN_STORAGE_KEY, token);
};

export const clearAccessToken = (): void => {
  if (typeof window === 'undefined') {
    return;
  }
  window.localStorage.removeItem(ACCESS_TOKEN_STORAGE_KEY);
};

export const emitUnauthorizedEvent = (): void => {
  if (typeof window === 'undefined') {
    return;
  }
  window.dispatchEvent(new Event(AUTH_UNAUTHORIZED_EVENT));
};

export const handleUnauthorizedSession = (): void => {
  clearAccessToken();
  emitUnauthorizedEvent();
};
