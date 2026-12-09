import { Cpu, HardDrive, LockKeyhole, Activity, FolderGit2, Plus, Server } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { ClusterEnvironment, ClusterOverviewSummary } from '@/api/modules/clusters';
import { cn } from '@/lib/utils';
import { calcUsagePercent, formatBytes, formatCPUMilli, progressVariantForPercent } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

const ENV_BADGE_CLASSES: Record<ClusterEnvironment, string> = {
  prod: 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-900/60 dark:bg-rose-950/40 dark:text-rose-300',
  staging: 'border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-900/60 dark:bg-violet-950/40 dark:text-violet-300',
  test: 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-900/60 dark:bg-amber-950/40 dark:text-amber-300',
  dev: 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-900/60 dark:bg-sky-950/40 dark:text-sky-300',
};

export function ClusterEnvBadge({ environment, className }: { environment: ClusterEnvironment; className?: string }) {
  return (
    <Badge variant="outline" className={cn('h-5 px-1.5 font-mono text-[10px] font-semibold uppercase tracking-wide', ENV_BADGE_CLASSES[environment], className)}>
      {environment}
    </Badge>
  );
}

export function ClusterKpiGrid({ summary }: { summary: ClusterOverviewSummary }) {
  const { t } = useTranslation();
  const allocCards = [
    {
      title: t('clusters.stats.cpuAllocation'),
      req: formatCPUMilli(summary.cpu_requested_milli),
      alloc: formatCPUMilli(summary.cpu_allocatable_milli),
      cap: formatCPUMilli(summary.cpu_capacity_milli),
      pct: calcUsagePercent(summary.cpu_requested_milli, summary.cpu_allocatable_milli),
      icon: Cpu,
      tone: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400',
    },
    {
      title: t('clusters.stats.memoryAllocation'),
      req: formatBytes(summary.memory_requested_bytes),
      alloc: formatBytes(summary.memory_allocatable_bytes),
      cap: formatBytes(summary.memory_capacity_bytes),
      pct: calcUsagePercent(summary.memory_requested_bytes, summary.memory_allocatable_bytes),
      icon: HardDrive,
      tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    },
  ];

  return (
    <div className="grid gap-4 @xl:grid-cols-2 @4xl:grid-cols-4">
      <Card className="transition-colors hover:border-primary/30">
        <CardContent className="p-4">
          <div className="flex items-start justify-between gap-2">
            <div>
              <p className="text-xs font-medium text-muted-foreground">{t('clusters.stats.totalClusters')}</p>
              <p className="mt-2 text-2xl font-bold tracking-tight tabular-nums">{summary.total_clusters}</p>
            </div>
            <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400"><Server className="size-4" /></div>
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground tabular-nums">
            <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
              <span className="size-1.5 rounded-full bg-emerald-500" />
              {t('clusters.stats.readyClusters')}: {summary.ready_clusters}
            </span>
            <span>·</span>
            <span className={summary.abnormal_clusters > 0 ? 'text-rose-600 dark:text-rose-400' : ''}>
              {t('clusters.stats.abnormalClusters')}: {summary.abnormal_clusters}
            </span>
            <span>·</span>
            <span>
              {t('clusters.stats.disabledClusters', { defaultValue: 'Disabled' })}: {summary.disabled_clusters}
            </span>
          </div>
        </CardContent>
      </Card>

      <Card className="transition-colors hover:border-primary/30">
        <CardContent className="p-4">
          <div className="flex items-start justify-between gap-2">
            <div>
              <p className="text-xs font-medium text-muted-foreground">
                <LabelWithTooltip label={t('clusters.stats.totalNodes')} tooltip={t('clusters.stats.totalNodesHelp')} />
              </p>
              <p className="mt-2 text-2xl font-bold tracking-tight tabular-nums">
                {summary.ready_nodes}<span className="text-base font-medium text-muted-foreground"> / {summary.total_nodes}</span>
              </p>
            </div>
            <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"><Activity className="size-4" /></div>
          </div>
          <p className="mt-3 text-xs text-muted-foreground tabular-nums">Pods: <span className="font-medium text-foreground">{summary.total_pods}</span></p>
        </CardContent>
      </Card>

      {allocCards.map(({ title, req, alloc, cap, pct, icon: Icon, tone }) => (
        <Card key={title} className="transition-colors hover:border-primary/30">
          <CardContent className="p-4">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <p className="text-xs font-medium text-muted-foreground">{title}</p>
                <p className="mt-2 truncate text-lg font-semibold tracking-tight tabular-nums">
                  {req}<span className="text-xs font-normal text-muted-foreground"> / {alloc}</span>
                </p>
              </div>
              <div className={cn('flex size-9 shrink-0 items-center justify-center rounded-lg', tone)}><Icon className="size-4" /></div>
            </div>
            <div className="mt-3 flex items-center gap-2">
              <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5 flex-1" />
              <span className="w-9 text-right text-[11px] font-medium text-muted-foreground tabular-nums">{pct}%</span>
            </div>
            <p className="mt-1.5 truncate text-[11px] text-muted-foreground tabular-nums">
              {t('clusters.stats.capacityLabel', { defaultValue: 'Capacity' })}: {cap}
            </p>
          </CardContent>
        </Card>
      ))}
    </div>
  );
}

export function ClusterOnboardingCard({ title, description, actionLabel, onAction }: {
  title: string; description: string; actionLabel?: string; onAction?: () => void;
}) {
  const { t } = useTranslation();
  const pillars = [
    { icon: LockKeyhole, tone: 'bg-blue-500/10 text-blue-600 dark:text-blue-400', title: t('clusters.onboarding.feature1Title'), desc: t('clusters.onboarding.feature1Desc') },
    { icon: Activity, tone: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400', title: t('clusters.onboarding.feature2Title'), desc: t('clusters.onboarding.feature2Desc') },
    { icon: FolderGit2, tone: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400', title: t('clusters.onboarding.feature3Title'), desc: t('clusters.onboarding.feature3Desc') },
  ];

  return (
    <div className="flex flex-col items-center px-6 py-10 text-center">
      <div className="flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary ring-1 ring-primary/15"><Server className="size-6" /></div>
      <h3 className="mt-4 text-base font-semibold tracking-tight">{title}</h3>
      <p className="mt-1.5 max-w-lg text-sm text-muted-foreground">{description}</p>
      {actionLabel && onAction && (
        <Button type="button" className="mt-5" onClick={onAction}><Plus className="mr-1.5 h-4 w-4" />{actionLabel}</Button>
      )}
      <div className="mt-8 grid w-full max-w-3xl gap-3 text-left md:grid-cols-3">
        {pillars.map(({ icon: Icon, tone, title: pt, desc }) => (
          <div key={pt} className="rounded-lg border bg-muted/25 p-3.5">
            <div className={cn('inline-flex size-7 items-center justify-center rounded-md', tone)}><Icon className="size-4" /></div>
            <div className="mt-2.5 text-xs font-semibold">{pt}</div>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{desc}</p>
          </div>
        ))}
      </div>
    </div>
  );
}

export function NodeResourceUsageBar({ kind, liveValue, requestedValue, allocatableValue, capacityValue }: {
  kind: 'cpu' | 'memory'; liveValue?: number | null; requestedValue: number; allocatableValue: number; capacityValue?: number;
}) {
  const { t } = useTranslation();
  const fmt = kind === 'cpu' ? formatCPUMilli : formatBytes;
  const hasLive = liveValue !== undefined && liveValue !== null;
  const reqPct = calcUsagePercent(requestedValue, allocatableValue);
  const livePct = hasLive ? calcUsagePercent(liveValue, allocatableValue) : null;
  const barPct = hasLive && livePct !== null ? livePct : reqPct;

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip>
        <TooltipTrigger asChild>
          <div className="cursor-help space-y-1">
            <div className="flex items-baseline justify-between gap-2 font-mono text-xs">
              <span className={hasLive ? 'font-medium text-foreground' : ''}>
                {hasLive ? fmt(liveValue) : fmt(requestedValue)}
                <span className="text-muted-foreground"> / {fmt(allocatableValue)}</span>
              </span>
              <span className={cn('text-[11px] tabular-nums', hasLive ? 'font-medium text-foreground' : 'text-muted-foreground')}>{barPct}%</span>
            </div>
            <Progress value={barPct} variant={progressVariantForPercent(barPct)} className="h-1.5" />
            {hasLive && <div className="font-mono text-[11px] text-muted-foreground">{t('metrics.reqLabel')} {fmt(requestedValue)} ({reqPct}%)</div>}
          </div>
        </TooltipTrigger>
        <TooltipContent side="top" align="start" className="w-64 space-y-1.5 p-3 text-xs">
          <div className="font-semibold">{t(kind === 'cpu' ? 'metrics.tooltip.cpuTitle' : 'metrics.tooltip.memTitle')}</div>
          <div className="space-y-1 font-mono text-[11px]">
            {hasLive && livePct !== null && (
              <div className="flex items-center justify-between gap-3"><span className="opacity-80">{t('metrics.tooltip.liveUsage')}</span><span className="font-semibold">{fmt(liveValue)} ({livePct}%)</span></div>
            )}
            <div className="flex items-center justify-between gap-3"><span className="opacity-80">{t('metrics.tooltip.requested')}</span><span>{fmt(requestedValue)} ({reqPct}%)</span></div>
            <div className="flex items-center justify-between gap-3"><span className="opacity-80">{t('metrics.tooltip.allocatable')}</span><span>{fmt(allocatableValue)}</span></div>
            {capacityValue !== undefined && capacityValue > 0 && capacityValue !== allocatableValue && (
              <div className="flex items-center justify-between gap-3"><span className="opacity-80">{t('metrics.tooltip.capacity')}</span><span>{fmt(capacityValue)}</span></div>
            )}
          </div>
          <div className="border-t border-background/20 pt-1.5 text-[11px] leading-snug opacity-80">
            {t(hasLive ? 'metrics.tooltip.liveHint' : 'metrics.tooltip.reqOnlyHint')}
          </div>
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}
