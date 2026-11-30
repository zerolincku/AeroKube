import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react';
import { createBrowserRouter, createHashRouter, Navigate, RouterProvider, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useStore } from '@/store/useStore';
import { can } from '@/api/modules/rbac';
import { navRoutes } from '@/lib/routes';
import { ROUTER_CONFIG } from '@/config/router';
import { APP_CONFIG } from '@/config/app';
import { AUTH_UNAUTHORIZED_EVENT, ACCESS_TOKEN_STORAGE_KEY, getAccessToken } from '@/auth/session';
import ThemeController from '@/components/ThemeController';
import Loading from '@/components/Loading';
import { Toaster } from '@/components/ui/sonner';
import { Button } from '@/components/ui/button';
import { ErrorNotice } from '@/components/rbac/shared';
import AppErrorBoundary from '@/components/AppErrorBoundary';
import './i18n';

const Layout = lazy(() => import('@/components/Layout'));
const Login = lazy(() => import('@/pages/Login'));
const NotFound = lazy(() => import('@/pages/NotFound'));

function Gate({ children, permission }: { children: ReactNode; permission?: string }) {
  const { t } = useTranslation();
  const location = useLocation();
  const ready = useStore((state) => state.authReady);
  const error = useStore((state) => state.authError);
  const identity = useStore((state) => state.identity);
  if (!ready) return <Loading />;
  if (error)
    return (
      <div className="mx-auto max-w-lg p-8">
        <ErrorNotice
          error={error}
          retry={() => {
            void useStore.getState().syncAuthFromStorage();
          }}
        />
        <Button
          variant="outline"
          className="mt-4"
          onClick={() => useStore.getState().handleUnauthorized()}
        >
          {t('rbac.returnLogin')}
        </Button>
      </div>
    );
  if (!identity) return <Navigate to="/login" replace />;
  if (identity.user.must_change_password && location.pathname !== '/account')
    return <Navigate to="/account" replace />;
  if (permission && !can(identity, permission))
    return (
      <div role="alert" className="rounded-xl border bg-card p-8">
        <h1 className="text-xl font-semibold">403 · {t('rbac.forbidden')}</h1>
        <p className="mt-3 text-sm text-muted-foreground">{t('rbac.forbiddenHint')}</p>
      </div>
    );
  return <>{children}</>;
}
function LoginRoute() {
  const ready = useStore((state) => state.authReady);
  const identity = useStore((state) => state.identity);
  if (!ready) return <Loading />;
  return identity ? (
    <Navigate to={identity.user.must_change_password ? '/account' : '/'} replace />
  ) : (
    <Login />
  );
}
function LegacyRouteRedirect({ to }: { to: string }) {
  const location = useLocation();
  return <Navigate to={`${to}${location.search}`} replace />;
}
export default function App() {
  const [router] = useState(() => {
    const createRouter = ROUTER_CONFIG.mode === 'hash' ? createHashRouter : createBrowserRouter;
    return createRouter([
      { path: '/login', element: <LoginRoute /> },
      {
        path: '/',
        element: <Gate><Layout /></Gate>,
        children: [
          ...navRoutes.map((route) => {
            const Component = route.component!;
            return {
              path: route.path,
              element: <Gate permission={route.permission}><Component /></Gate>,
            };
          }),
          { path: '/workloads', element: <LegacyRouteRedirect to="/deployments" /> },
          { path: '*', element: <NotFound /> },
        ],
      },
    ], { basename: ROUTER_CONFIG.basename || undefined });
  });
  const syncAuthFromStorage = useStore((state) => state.syncAuthFromStorage);
  useEffect(() => {
    document.title = APP_CONFIG.brand;
    const refresh = () => {
      void syncAuthFromStorage();
    };
    const expired = () => useStore.getState().handleUnauthorized();
    const storage = (event: StorageEvent) => {
      if (!event.key || event.key === ACCESS_TOKEN_STORAGE_KEY) refresh();
    };
    const focused = () => {
      if (getAccessToken() && document.visibilityState === 'visible') refresh();
    };
    refresh();
    const interval = window.setInterval(focused, 30000);
    window.addEventListener(AUTH_UNAUTHORIZED_EVENT, expired);
    window.addEventListener('storage', storage);
    window.addEventListener('focus', focused);
    return () => {
      window.clearInterval(interval);
      window.removeEventListener(AUTH_UNAUTHORIZED_EVENT, expired);
      window.removeEventListener('storage', storage);
      window.removeEventListener('focus', focused);
    };
  }, [syncAuthFromStorage]);
  return (
    <AppErrorBoundary>
        <ThemeController />
        <Suspense fallback={<Loading />}>
          <RouterProvider router={router} />
        </Suspense>
        <Toaster position="top-center" />
    </AppErrorBoundary>
  );
}
