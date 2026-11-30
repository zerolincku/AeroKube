import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  ArrowRight,
  ChevronDown,
  ChevronUp,
  FolderGit2,
  KeyRound,
  ScrollText,
  Server,
  ShieldCheck,
  Users,
} from 'lucide-react';
import { can, type Page, type Resource } from '@/api/modules/rbac';
import type { ClusterListResult, ClusterOverviewSummary } from '@/api/modules/clusters';
import { useStore } from '@/store/useStore';
import { useRemote } from '@/hooks/use-remote';
import { ErrorNotice, PageHeader } from '@/components/rbac/shared';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, progressVariantForPercent } from '@/lib/format';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { StatusBadge } from '@/components/ui/status-badge';
import {
  ClusterEnvBadge,
  ClusterKpiGrid,
  ClusterOnboardingCard,
} from '@/components/clusters/cluster-ui';

const emptySummary: ClusterOverviewSummary = {
  total_clusters: 0,
  ready_clusters: 0,
  abnormal_clusters: 0,
  disabled_clusters: 0,
  total_nodes: 0,
  ready_nodes: 0,
  total_pods: 0,
  cpu_capacity_milli: 0,
  cpu_allocatable_milli: 0,
  cpu_requested_milli: 0,
  memory_capacity_bytes: 0,
  memory_allocatable_bytes: 0,
  memory_requested_bytes: 0,
};

function GovernanceMetricRow({ kind }: { kind: 'users' | 'roles' | 'permissions' }) {
  const { t } = useTranslation();
  const result = useRemote<Page<Resource>>(`/rbac/${kind}`, { page_size: 1 });
  const Icon = kind === 'users' ? Users : kind === 'roles' ? ShieldCheck : KeyRound;

  return (
    <Link
      to={`/rbac/${kind}`}
      className="flex items-center justify-between rounded-lg border bg-muted/20 px-3.5 py-2.5 transition-colors hover:border-primary/40 hover:bg-accent/40"
    >
      <div className="flex items-center gap-2.5">
        <span className="flex size-8 items-center justify-center rounded-md bg-primary/10 text-primary">
          <Icon className="size-4" />
        </span>
        <span className="text-sm font-medium">{t(`rbac.${kind}`)}</span>
      </div>
      <div className="flex items-center gap-2">
        <span className="text-lg font-semibold tabular-nums">{result.data?.total ?? '—'}</span>
        <ArrowRight className="size-3.5 text-muted-foreground" />
      </div>
    </Link>
  );
}

function ClusterInventoryCard({
  result,
  canWrite,
}: {
  result: ReturnType<typeof useRemote<ClusterListResult>>;
  canWrite: boolean;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const clusters = result.data?.items ?? [];

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-3.5">
        <div>
          <CardTitle className="text-base">{t('overview.clusterInventory')}</CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('overview.clusterInventoryHint')}
          </p>
        </div>
        <Button variant="ghost" size="sm" asChild className="h-8 text-xs">
          <Link to={ROUTE_PATHS.CLUSTERS}>
            {t('overview.viewAllClusters')}
            <ArrowRight className="ml-1 h-3.5 w-3.5" />
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <ErrorNotice error={result.error} retry={result.reload} />
        {!result.error && clusters.length === 0 ? (
          <ClusterOnboardingCard
            title={t('overview.noClustersTitle')}
            description={t('overview.noClustersDesc')}
            actionLabel={canWrite ? t('overview.importCluster') : undefined}
            onAction={canWrite ? () => navigate(ROUTE_PATHS.CLUSTERS) : undefined}
          />
        ) : (
          <div className="divide-y">
            {clusters.map((cluster) => {
              const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
              const cpuPct = calcUsagePercent(
                cluster.cpu_requested_milli,
                cluster.cpu_allocatable_milli,
              );
              const memPct = calcUsagePercent(
                cluster.memory_requested_bytes,
                cluster.memory_allocatable_bytes,
              );
              return (
                <div
                  key={cluster.id}
                  className="flex flex-col gap-3 px-5 py-3.5 transition-colors hover:bg-muted/30 sm:flex-row sm:items-center sm:justify-between"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`}
                        className="truncate text-sm font-semibold hover:text-primary hover:underline"
                      >
                        {cluster.name}
                      </Link>
                      <ClusterEnvBadge environment={cluster.environment} />
                      <StatusBadge
                        status={effectiveStatus}
                        dot
                        label={t(`clusters.status.${effectiveStatus}`)}
                      />
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                      <span className="font-mono">{cluster.code}</span>
                      {cluster.kubernetes_version && (
                        <>
                          <span>·</span>
                          <span className="font-mono">{cluster.kubernetes_version}</span>
                        </>
                      )}
                      <span>·</span>
                      <span className="tabular-nums">
                        {t('clusters.columns.nodes')}: {cluster.node_ready_count}/{cluster.node_count}
                      </span>
                    </div>
                  </div>

                  <div className="flex items-center gap-5">
                    <div className="hidden w-28 space-y-1 sm:block">
                      <div className="flex justify-between text-[11px] text-muted-foreground tabular-nums">
                        <span>CPU</span>
                        <span>{cpuPct}%</span>
                      </div>
                      <Progress
                        value={cpuPct}
                        variant={progressVariantForPercent(cpuPct)}
                        className="h-1.5"
                      />
                    </div>
                    <div className="hidden w-28 space-y-1 sm:block">
                      <div className="flex justify-between text-[11px] text-muted-foreground tabular-nums">
                        <span>MEM</span>
                        <span>{memPct}%</span>
                      </div>
                      <Progress
                        value={memPct}
                        variant={progressVariantForPercent(memPct)}
                        className="h-1.5"
                      />
                    </div>
                    <Button variant="outline" size="sm" className="h-8 text-xs" asChild>
                      <Link to={`${ROUTE_PATHS.NAMESPACES}?cluster=${cluster.id}`}>
                        <FolderGit2 className="mr-1.5 h-3.5 w-3.5" />
                        {t('namespaces.nav')}
                      </Link>
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

export default function Overview() {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const [showPermissions, setShowPermissions] = useState(false);

  if (!identity) return null;

  const canReadClusters = can(identity, 'clusters.read');
  const canWriteClusters = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const readableKinds = (['users', 'roles', 'permissions'] as const).filter((kind) =>
    can(identity, `rbac.${kind}.read`),
  );

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('app.overview')}
        description={t('rbac.welcome', {
          name: identity.user.display_name || identity.user.username,
        })}
      >
        {canReadNamespaces && (
          <Button variant="outline" asChild>
            <Link to={ROUTE_PATHS.NAMESPACES}>
              <FolderGit2 className="mr-1.5 h-4 w-4" />
              {t('namespaces.nav')}
            </Link>
          </Button>
        )}
        {canReadClusters && (
          <Button asChild>
            <Link to={ROUTE_PATHS.CLUSTERS}>
              <Server className="mr-1.5 h-4 w-4" />
              {t('clusters.nav')}
            </Link>
          </Button>
        )}
      </PageHeader>

      {canReadClusters && <ClusterKpiSectionWrapper canWrite={canWriteClusters} readableKinds={readableKinds} showPermissions={showPermissions} onTogglePermissions={() => setShowPermissions((prev) => !prev)} />}
      {!canReadClusters && (
        <GovernancePanel
          readableKinds={readableKinds}
          showPermissions={showPermissions}
          onTogglePermissions={() => setShowPermissions((prev) => !prev)}
        />
      )}
    </div>
  );
}

function ClusterKpiSectionWrapper({
  canWrite,
  readableKinds,
  showPermissions,
  onTogglePermissions,
}: {
  canWrite: boolean;
  readableKinds: readonly ('users' | 'roles' | 'permissions')[];
  showPermissions: boolean;
  onTogglePermissions: () => void;
}) {
  const clustersResult = useRemote<ClusterListResult>('/clusters', { page: 1, page_size: 6 });
  const summary = clustersResult.data?.summary ?? emptySummary;

  return (
    <>
      <ClusterKpiGrid summary={summary} />
      <div className="grid gap-5 @4xl:grid-cols-12">
        <div className="@4xl:col-span-8">
          <ClusterInventoryCard result={clustersResult} canWrite={canWrite} />
        </div>
        <div className="space-y-5 @4xl:col-span-4">
          <GovernancePanel
            readableKinds={readableKinds}
            showPermissions={showPermissions}
            onTogglePermissions={onTogglePermissions}
          />
        </div>
      </div>
    </>
  );
}

function GovernancePanel({
  readableKinds,
  showPermissions,
  onTogglePermissions,
}: {
  readableKinds: readonly ('users' | 'roles' | 'permissions')[];
  showPermissions: boolean;
  onTogglePermissions: () => void;
}) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  if (!identity) return null;

  return (
    <>
      {readableKinds.length > 0 && (
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-3">
            <CardTitle className="text-base">{t('overview.platformStats')}</CardTitle>
            {can(identity, 'rbac.audit.read') && (
              <Link
                to="/rbac/audit-logs"
                className="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
              >
                <ScrollText className="size-3.5" />
                {t('overview.viewAudits')}
              </Link>
            )}
          </CardHeader>
          <CardContent className="space-y-2.5">
            {readableKinds.map((kind) => (
              <GovernanceMetricRow key={kind} kind={kind} />
            ))}
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between">
            <CardTitle className="text-base">{t('rbac.myAccess')}</CardTitle>
            <Link to="/account" className="text-xs font-medium text-primary hover:underline">
              {t('rbac.account')}
            </Link>
          </div>
          <p className="text-xs text-muted-foreground">{t('rbac.accessHint')}</p>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap gap-1.5">
            {identity.roles.map((role) => (
              <Badge key={role.id} variant="secondary" className="font-medium">
                {role.name}
                {!role.enabled && ` (${t('rbac.disabled')})`}
              </Badge>
            ))}
          </div>

          {identity.permissions.length > 0 ? (
            <div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs text-muted-foreground"
                onClick={onTogglePermissions}
              >
                {showPermissions ? (
                  <>
                    <ChevronUp className="mr-1 h-3.5 w-3.5" />
                    {t('overview.hidePermissions')}
                  </>
                ) : (
                  <>
                    <ChevronDown className="mr-1 h-3.5 w-3.5" />
                    {t('overview.showPermissions', { count: identity.permissions.length })}
                  </>
                )}
              </Button>
              {showPermissions && (
                <div className="mt-2.5 flex max-h-56 flex-wrap gap-1.5 overflow-auto rounded-lg border bg-muted/20 p-2.5">
                  {identity.permissions.map((permission) => (
                    <code
                      key={permission}
                      className="rounded border bg-background px-1.5 py-0.5 font-mono text-[11px]"
                    >
                      {permission}
                    </code>
                  ))}
                </div>
              )}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">{t('rbac.noPermissions')}</p>
          )}
        </CardContent>
      </Card>
    </>
  );
}
