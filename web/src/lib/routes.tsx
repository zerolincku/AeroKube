import { lazy } from 'react';
import type React from 'react';
import {
  LayoutDashboard,
  Server,
  FolderGit2,
  Users,
  ShieldCheck,
  KeyRound,
  ScrollText,
  UserRound,
  type LucideIcon,
} from 'lucide-react';
import { can, type Identity } from '@/api/modules/rbac';
import { matchPath } from 'react-router-dom';

export type RouteGroup = 'workspace' | 'infra' | 'governance';

export type RouteConfig = {
  path: string;
  label: string;
  labelKey: string;
  group?: RouteGroup;
  icon?: LucideIcon;
  component?: React.ComponentType;
  children?: RouteConfig[];
  permission?: string;
  hidden?: boolean;
  parentPath?: string;
};
export const navRoutes: RouteConfig[] = [
  ...(['users', 'roles', 'permissions'] as const).map((kind) => ({
    path: `/rbac/${kind}/:resourceId`,
    label: 'Details',
    labelKey: 'rbac.details',
    permission: `rbac.${kind}.read`,
    hidden: true,
    parentPath: `/rbac/${kind}`,
    component: lazy(() =>
      import('@/pages/rbac/ResourceWorkspace').then((module) => ({
        default:
          kind === 'users'
            ? module.UserWorkspace
            : kind === 'roles'
            ? module.RoleWorkspace
            : module.PermissionWorkspace,
      }))
    ),
  })),
  {
    path: '/rbac/roles/:roleId/members',
    label: 'Role members',
    labelKey: 'rbac.memberManagement',
    permission: 'rbac.roles.read',
    hidden: true,
    component: lazy(() => import('@/pages/rbac/RoleMembersPage')),
  },
  {
    path: '/clusters/:clusterId',
    label: 'Cluster Details',
    labelKey: 'clusters.detailNav',
    permission: 'clusters.read',
    hidden: true,
    parentPath: '/clusters',
    component: lazy(() => import('@/pages/clusters/ClusterDetailPage')),
  },
  {
    path: '/',
    label: 'Platform Overview',
    labelKey: 'app.overview',
    group: 'workspace',
    icon: LayoutDashboard,
    component: lazy(() => import('@/pages/rbac/Overview')),
  },
  {
    path: '/clusters',
    label: 'Clusters',
    labelKey: 'clusters.nav',
    group: 'infra',
    icon: Server,
    permission: 'clusters.read',
    component: lazy(() => import('@/pages/clusters/ClusterListPage')),
  },
  {
    path: '/namespaces',
    label: 'Namespaces',
    labelKey: 'namespaces.nav',
    group: 'infra',
    icon: FolderGit2,
    permission: 'namespaces.read',
    component: lazy(() => import('@/pages/namespaces/NamespaceListPage')),
  },
  {
    path: '/rbac/users',
    label: 'Users',
    labelKey: 'rbac.users',
    group: 'governance',
    icon: Users,
    permission: 'rbac.users.read',
    component: lazy(() =>
      import('@/pages/rbac/Resources').then((module) => ({ default: module.UsersPage }))
    ),
  },
  {
    path: '/rbac/roles',
    label: 'Roles',
    labelKey: 'rbac.roles',
    group: 'governance',
    icon: ShieldCheck,
    permission: 'rbac.roles.read',
    component: lazy(() =>
      import('@/pages/rbac/Resources').then((module) => ({ default: module.RolesPage }))
    ),
  },
  {
    path: '/rbac/permissions',
    label: 'Permissions',
    labelKey: 'rbac.permissions',
    group: 'governance',
    icon: KeyRound,
    permission: 'rbac.permissions.read',
    component: lazy(() =>
      import('@/pages/rbac/Resources').then((module) => ({ default: module.PermissionsPage }))
    ),
  },
  {
    path: '/rbac/audit-logs',
    label: 'Audit logs',
    labelKey: 'rbac.audits',
    group: 'governance',
    icon: ScrollText,
    permission: 'rbac.audit.read',
    component: lazy(() => import('@/pages/rbac/Audits')),
  },
  {
    path: '/account',
    label: 'Account security',
    labelKey: 'rbac.account',
    group: 'governance',
    icon: UserRound,
    component: lazy(() => import('@/pages/rbac/Account')),
  },
];
export function visibleRoutes(identity: Identity | null): RouteConfig[] {
  return navRoutes.filter(
    (route) => !route.hidden && (route.path === '/account' || can(identity, route.permission))
  );
}
export function findRouteWithParents(
  routes: RouteConfig[],
  targetPath: string,
  parents: RouteConfig[] = []
): { route: RouteConfig; ancestors: RouteConfig[] } | null {
  for (const route of routes) {
    if (matchPath(route.path, targetPath))
      return {
        route,
        ancestors: route.hidden
          ? navRoutes.filter((item) => item.path === (route.parentPath || '/rbac/roles'))
          : parents,
      };
    if (route.children) {
      const found = findRouteWithParents(route.children, targetPath, [...parents, route]);
      if (found) return found;
    }
  }
  return null;
}
