import { lazy } from 'react';
import type React from 'react';
import {
  LayoutDashboard, Server, HardDrive, FolderGit2, Layers, Database, Cpu, CheckSquare,
  Clock, Box, Network, Globe, FileCode2, LockKeyhole, HardDriveDownload, Layers3,
  Puzzle, Users, ShieldCheck, KeyRound, ScrollText, Settings, ListChecks, UserRound,
  Activity, Scale, ShieldAlert, GitBranch, HardDriveUpload, Camera, Disc, Shield,
  Route, Share2, Lock, Gauge, Landmark, Package,
  type LucideIcon,
} from 'lucide-react';
import { can, type Identity } from '@/api/modules/rbac';
import { matchPath } from 'react-router-dom';

export type RouteGroup = 'workspace' | 'infra' | 'workloads' | 'network' | 'config' | 'storage' | 'extensions' | 'clusterGovernance' | 'governance' | 'system';

export type RouteConfig = {
  path: string;
  label: string;
  labelKey: string;
  group?: RouteGroup;
  icon?: LucideIcon;
  component?: React.ComponentType;
  children?: RouteConfig[];
  permission?: string;
  anyPermissions?: string[];
  hidden?: boolean;
  hideInSidebar?: boolean;
  parentPath?: string;
};

const lazyNamed = <K extends string, M extends Record<K, React.ComponentType>>(
  loader: () => Promise<M>,
  pick: K,
) => lazy(() => loader().then((m) => ({ default: m[pick] })));

const loadWorkload = () => import('@/pages/workloads/WorkloadListPage');
const loadAutoscaling = () => import('@/pages/workloads/AutoscalingAvailabilityPage');
const loadNetCfg = () => import('@/pages/resources/NetworkConfigPage');
const loadStorage = () => import('@/pages/resources/StorageIngressPage');
const loadStorageExt = () => import('@/pages/resources/StorageExtendedPage');
const loadNetSec = () => import('@/pages/resources/NetworkSecurityPage');
const loadGov = () => import('@/pages/resources/GovernanceAdmissionPage');
const loadRbacRes = () => import('@/pages/rbac/Resources');
const loadWorkspace = () => import('@/pages/rbac/ResourceWorkspace');

export const navRoutes: RouteConfig[] = [
  ...([
    ['users', 'UserWorkspace'],
    ['roles', 'RoleWorkspace'],
    ['permissions', 'PermissionWorkspace'],
  ] as const).map(([kind, exportName]) => ({
    path: `/rbac/${kind}/:resourceId`, label: 'Details', labelKey: 'rbac.details',
    permission: `rbac.${kind}.read`, hidden: true, parentPath: `/rbac/${kind}`,
    component: lazyNamed(loadWorkspace, exportName),
  })),
  { path: '/rbac/roles/:roleId/members', label: 'Role members', labelKey: 'rbac.memberManagement', permission: 'rbac.roles.read', hidden: true, component: lazy(() => import('@/pages/rbac/RoleMembersPage')) },
  { path: '/clusters/:clusterId', label: 'Cluster Details', labelKey: 'clusters.detailNav', permission: 'clusters.read', hidden: true, parentPath: '/clusters', component: lazy(() => import('@/pages/clusters/ClusterDetailPage')) },
  { path: '/', label: 'Platform Overview', labelKey: 'app.overview', group: 'workspace', icon: LayoutDashboard, component: lazy(() => import('@/pages/rbac/Overview')) },
  { path: '/events', label: 'Cluster Events', labelKey: 'eventsCenter.nav', group: 'workspace', icon: Activity, permission: 'clusters.read', component: lazyNamed(() => import('@/pages/events/ClusterEventsPage'), 'ClusterEventsPage') },
  { path: '/tasks', label: 'Task center', labelKey: 'tasks.nav', group: 'workspace', icon: ListChecks, permission: 'clusters.read', component: lazy(() => import('@/pages/tasks/TaskListPage')) },
  { path: '/clusters', label: 'Clusters', labelKey: 'clusters.nav', group: 'infra', icon: Server, permission: 'clusters.read', component: lazy(() => import('@/pages/clusters/ClusterListPage')) },
  { path: '/nodes', label: 'Node', labelKey: 'nodes.nav', group: 'infra', icon: HardDrive, permission: 'clusters.read', component: lazy(() => import('@/pages/clusters/NodeListPage')) },
  { path: '/namespaces', label: 'Namespaces', labelKey: 'namespaces.nav', group: 'infra', icon: FolderGit2, permission: 'namespaces.read', component: lazy(() => import('@/pages/namespaces/NamespaceListPage')) },
  { path: '/deployments', label: 'Deployments', labelKey: 'workloads.pages.deployments.nav', group: 'workloads', icon: Layers, permission: 'workloads.read', component: lazyNamed(loadWorkload, 'DeploymentListPage') },
  { path: '/statefulsets', label: 'StatefulSets', labelKey: 'workloads.pages.statefulsets.nav', group: 'workloads', icon: Database, permission: 'workloads.read', component: lazyNamed(loadWorkload, 'StatefulSetListPage') },
  { path: '/daemonsets', label: 'DaemonSets', labelKey: 'workloads.pages.daemonsets.nav', group: 'workloads', icon: Cpu, permission: 'workloads.read', component: lazyNamed(loadWorkload, 'DaemonSetListPage') },
  { path: '/cronjobs', label: 'CronJobs', labelKey: 'workloads.pages.cronjobs.nav', group: 'workloads', icon: Clock, permission: 'workloads.read', component: lazyNamed(loadWorkload, 'CronJobListPage') },
  { path: '/jobs', label: 'Jobs', labelKey: 'workloads.pages.jobs.nav', group: 'workloads', icon: CheckSquare, permission: 'workloads.read', component: lazyNamed(loadWorkload, 'JobListPage') },
  { path: '/replicasets', label: 'ReplicaSets', labelKey: 'autoscaling.pages.replicasets.nav', group: 'workloads', icon: GitBranch, permission: 'workloads.read', component: lazyNamed(loadAutoscaling, 'ReplicaSetListPage') },
  { path: '/pods', label: 'Pods', labelKey: 'pods.nav', group: 'workloads', icon: Box, permission: 'workloads.read', component: lazy(() => import('@/pages/workloads/PodListPage')) },
  { path: '/hpas', label: 'HPA', labelKey: 'autoscaling.pages.hpas.nav', group: 'workloads', icon: Scale, permission: 'workloads.read', component: lazyNamed(loadAutoscaling, 'HpaListPage') },
  { path: '/pdbs', label: 'PDB', labelKey: 'autoscaling.pages.pdbs.nav', group: 'workloads', icon: ShieldAlert, permission: 'workloads.read', component: lazyNamed(loadAutoscaling, 'PdbListPage') },
  { path: '/services', label: 'Services', labelKey: 'k8sResources.pages.services.nav', group: 'network', icon: Network, permission: 'resources.read', component: lazyNamed(loadNetCfg, 'ServiceListPage') },
  { path: '/ingresses', label: 'Ingress', labelKey: 'k8sResources.pages.ingresses.nav', group: 'network', icon: Globe, permission: 'resources.read', component: lazyNamed(loadStorage, 'IngressListPage') },
  { path: '/ingressclasses', label: 'IngressClasses', labelKey: 'netSec.ingressClass.nav', group: 'network', icon: Route, permission: 'resources.read', component: lazyNamed(loadNetSec, 'IngressClassListPage') },
  { path: '/endpointslices', label: 'EndpointSlices', labelKey: 'netSec.endpointSlice.nav', group: 'network', icon: Share2, permission: 'resources.read', component: lazyNamed(loadNetSec, 'EndpointSliceListPage') },
  { path: '/networkpolicies', label: 'NetworkPolicies', labelKey: 'netSec.netpol.nav', group: 'network', icon: Shield, permission: 'resources.read', component: lazyNamed(loadNetSec, 'NetworkPolicyListPage') },
  { path: '/configmaps', label: 'ConfigMaps', labelKey: 'k8sResources.pages.configmaps.nav', group: 'config', icon: FileCode2, permission: 'resources.read', component: lazyNamed(loadNetCfg, 'ConfigMapListPage') },
  { path: '/secrets', label: 'Secrets', labelKey: 'k8sResources.pages.secrets.nav', group: 'config', icon: LockKeyhole, permission: 'resources.read', component: lazyNamed(loadNetCfg, 'SecretListPage') },
  { path: '/quotas', label: 'Quotas & Limits', labelKey: 'governance.quotas.nav', group: 'config', icon: Gauge, permission: 'resources.read', component: lazyNamed(loadGov, 'QuotasLimitsPage') },
  { path: '/pvcs', label: 'PVC', labelKey: 'k8sResources.pages.pvcs.nav', group: 'storage', icon: HardDriveDownload, permission: 'resources.read', component: lazyNamed(loadStorage, 'PVCListPage') },
  { path: '/pvs', label: 'PersistentVolumes', labelKey: 'storageExt.pv.nav', group: 'storage', icon: HardDriveUpload, permission: 'clusters.read', component: lazyNamed(loadStorageExt, 'PVListPage') },
  { path: '/storageclasses', label: 'StorageClass', labelKey: 'k8sResources.pages.storageclasses.nav', group: 'storage', icon: Layers3, permission: 'resources.read', component: lazyNamed(loadStorage, 'StorageClassListPage') },
  { path: '/volumesnapshots', label: 'VolumeSnapshots', labelKey: 'storageExt.snapshot.nav', group: 'storage', icon: Camera, permission: 'resources.read', component: lazyNamed(loadStorageExt, 'VolumeSnapshotListPage') },
  { path: '/csidrivers', label: 'CSI Drivers', labelKey: 'storageExt.csi.nav', group: 'storage', icon: Disc, permission: 'resources.read', component: lazyNamed(loadStorageExt, 'CSIDriverListPage') },
  { path: '/helm-releases', label: 'Helm Releases', labelKey: 'helm.nav', group: 'extensions', icon: Package, permission: 'resources.read', component: lazyNamed(() => import('@/pages/resources/HelmReleasesPage'), 'HelmReleasesPage') },
  { path: '/crds', label: 'CRD', labelKey: 'crds.nav', group: 'extensions', icon: Puzzle, permission: 'resources.read', component: lazy(() => import('@/pages/resources/CRDListPage')) },
  { path: '/k8s-rbac', label: 'K8s RBAC', labelKey: 'k8sRbac.nav', group: 'clusterGovernance', icon: Lock, permission: 'clusters.read', component: lazyNamed(() => import('@/pages/resources/K8sRbacPage'), 'K8sRbacPage') },
  { path: '/governance', label: 'Cluster Governance', labelKey: 'governance.cluster.nav', group: 'clusterGovernance', icon: Landmark, permission: 'clusters.read', component: lazyNamed(loadGov, 'ClusterGovernancePage') },
  { path: '/rbac/users', label: 'Users', labelKey: 'rbac.users', group: 'governance', icon: Users, permission: 'rbac.users.read', component: lazyNamed(loadRbacRes, 'UsersPage') },
  { path: '/rbac/roles', label: 'Roles', labelKey: 'rbac.roles', group: 'governance', icon: ShieldCheck, permission: 'rbac.roles.read', component: lazyNamed(loadRbacRes, 'RolesPage') },
  { path: '/rbac/permissions', label: 'Permissions', labelKey: 'rbac.permissions', group: 'governance', icon: KeyRound, permission: 'rbac.permissions.read', component: lazyNamed(loadRbacRes, 'PermissionsPage') },
  { path: '/rbac/audit-logs', label: 'Audit logs', labelKey: 'rbac.audits', group: 'governance', icon: ScrollText, permission: 'rbac.audit.read', component: lazy(() => import('@/pages/rbac/Audits')) },
  { path: '/settings', label: 'System settings', labelKey: 'systemSettings.nav', group: 'system', icon: Settings, anyPermissions: ['ai.config.write', 'settings.resources.write'], component: lazy(() => import('@/pages/settings/SystemSettingsPage')) },
  { path: '/account', label: 'Account security', labelKey: 'rbac.account', group: 'system', hideInSidebar: true, icon: UserRound, component: lazy(() => import('@/pages/rbac/Account')) },
];

export function canAccessRoute(identity: Identity | null, route: Pick<RouteConfig, 'path' | 'permission' | 'anyPermissions'>): boolean {
  if (route.path === '/account') return true;
  if (route.anyPermissions?.length) {
    return route.anyPermissions.some((p) => can(identity, p));
  }
  return can(identity, route.permission);
}

export function visibleRoutes(identity: Identity | null): RouteConfig[] {
  return navRoutes.filter((r) => !r.hidden && canAccessRoute(identity, r));
}

export function findRouteWithParents(
  routes: RouteConfig[], targetPath: string, parents: RouteConfig[] = [],
): { route: RouteConfig; ancestors: RouteConfig[] } | null {
  for (const route of routes) {
    if (matchPath(route.path, targetPath)) {
      return {
        route,
        ancestors: route.hidden ? navRoutes.filter((item) => item.path === (route.parentPath || '/rbac/roles')) : parents,
      };
    }
    if (route.children) {
      const found = findRouteWithParents(route.children, targetPath, [...parents, route]);
      if (found) return found;
    }
  }
  return null;
}
