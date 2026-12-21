import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';
import { Card } from '@/components/ui/card';

/**
 * Compact single-strip Bento telemetry header (~64–72px tall) matching the
 * Concept A ("Top-Nav Pearl / Obsidian Precision") visual system without
 * crowding the resource table below the fold.
 */
export function PrecisionBentoGrid({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <Card className={cn('grid grid-cols-1 divide-y divide-border/80 overflow-hidden lg:grid-cols-12 lg:divide-x lg:divide-y-0', className)}>
      {children}
    </Card>
  );
}

/**
 * Left wide section: crisp tabular figures + slim proportional bar + compact sparkline.
 */
export function ComputeHealthBentoCard({
  title,
  primaryValue,
  primaryLabel,
  secondaryValue,
  secondaryLabel,
  segments,
  sparkValues,
  sparkColor = '#2563eb',
  className,
}: {
  title: string;
  primaryValue: ReactNode;
  primaryLabel: string;
  secondaryValue?: ReactNode;
  secondaryLabel?: string;
  segments: Array<{ key: string; value: number; colorClass: string; label?: string }>;
  sparkValues?: number[];
  sparkColor?: string;
  className?: string;
}) {
  const total = segments.reduce((sum, s) => sum + Math.max(0, s.value), 0);
  const safeSpark = sparkValues && sparkValues.length >= 2 ? sparkValues : [18, 28, 22, 34, 30, 48, 42, 60];
  const min = Math.min(...safeSpark);
  const max = Math.max(...safeSpark);
  const range = Math.max(1, max - min);
  const width = 120;
  const height = 34;
  const pts = safeSpark.map((v, idx) => {
    const x = (idx / (safeSpark.length - 1)) * width;
    const y = height - 4 - ((v - min) / range) * (height - 8);
    return [x, y] as const;
  });
  const linePath = pts.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ');
  const areaPath = `${linePath} L${width},${height} L0,${height} Z`;
  const gradId = `bento-spark-${title.replace(/[^a-zA-Z0-9]/g, '').toLowerCase() || 'default'}`;

  return (
    <div className={cn('flex flex-col justify-center gap-2 px-4 py-2.5 lg:col-span-5', className)}>
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0 flex flex-wrap items-baseline gap-x-4 gap-y-0.5">
          <span className="text-[11px] font-medium text-muted-foreground">{title}</span>
          <div className="flex items-baseline gap-1">
            <span className="font-mono text-lg font-semibold leading-none tracking-tight tabular-nums text-foreground">
              {primaryValue}
            </span>
            <span className="text-[11px] text-muted-foreground">{primaryLabel}</span>
          </div>
          {secondaryValue !== undefined && (
            <div className="flex items-baseline gap-1">
              <span className="font-mono text-lg font-semibold leading-none tracking-tight tabular-nums text-foreground">
                {secondaryValue}
              </span>
              {secondaryLabel && <span className="text-[11px] text-muted-foreground">{secondaryLabel}</span>}
            </div>
          )}
        </div>
        <svg
          viewBox={`0 0 ${width} ${height}`}
          className="hidden h-[30px] w-[96px] shrink-0 overflow-visible sm:block"
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={sparkColor} stopOpacity="0.22" />
              <stop offset="100%" stopColor={sparkColor} stopOpacity="0" />
            </linearGradient>
          </defs>
          <path d={areaPath} fill={`url(#${gradId})`} />
          <path d={linePath} fill="none" stroke={sparkColor} strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </div>

      {/* Stacked proportional health bar */}
      <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted gap-0.5">
        {total === 0 ? (
          <div className="h-full w-full bg-muted" />
        ) : (
          segments
            .filter((s) => s.value > 0)
            .map((s) => (
              <div
                key={s.key}
                title={s.label ? `${s.label}: ${s.value}` : String(s.value)}
                style={{ width: `${(s.value / total) * 100}%` }}
                className={cn('h-full first:rounded-l-full last:rounded-r-full transition-all', s.colorClass)}
              />
            ))
        )}
      </div>
    </div>
  );
}

/**
 * Center compact ring/donut section for GPU Pool / Replica Readiness.
 */
export function RingMetricBentoCard({
  title,
  value,
  subtitle,
  percent,
  ringColor = '#7c3aed',
  chips,
  footer,
  className,
}: {
  title: string;
  value: ReactNode;
  subtitle?: ReactNode;
  percent: number;
  ringColor?: string;
  chips?: Array<{ key: string; label: string; dotColorClass?: string }>;
  footer?: ReactNode;
  className?: string;
}) {
  const clamped = Math.max(0, Math.min(100, Number.isFinite(percent) ? percent : 0));
  const r = 16;
  const circ = 2 * Math.PI * r;
  const offset = circ - (clamped / 100) * circ;

  return (
    <div className={cn('flex items-center gap-3 px-4 py-2.5 lg:col-span-3', className)}>
      <div className="relative h-10 w-10 shrink-0">
        <svg viewBox="0 0 40 40" className="h-full w-full -rotate-90" aria-hidden="true">
          <circle cx="20" cy="20" r={r} fill="none" stroke="currentColor" strokeWidth="4.5" className="text-muted/80" />
          <circle
            cx="20"
            cy="20"
            r={r}
            fill="none"
            stroke={ringColor}
            strokeWidth="4.5"
            strokeLinecap="round"
            strokeDasharray={circ}
            strokeDashoffset={offset}
            className="transition-all duration-300"
          />
        </svg>
      </div>
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-[11px] font-medium text-muted-foreground">{title}</span>
          {chips && chips.length > 0 && (
            <div className="flex shrink-0 items-center gap-1">
              {chips.map((c) => (
                <span
                  key={c.key}
                  className="inline-flex items-center gap-1 rounded border border-border/80 bg-muted/40 px-1.5 py-px font-mono text-[10px] font-medium text-foreground"
                >
                  {c.dotColorClass && <span className={cn('h-1.5 w-1.5 rounded-full', c.dotColorClass)} />}
                  <span>{c.label}</span>
                </span>
              ))}
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="truncate font-mono text-sm font-semibold leading-none tracking-tight tabular-nums text-foreground">
            {value}
          </span>
          {(subtitle || footer) && (
            <span className="truncate text-[11px] text-muted-foreground">{subtitle || footer}</span>
          )}
        </div>
      </div>
    </div>
  );
}

/**
 * Right compact node blade strip section.
 */
export interface MiniNodeBlade {
  name: string;
  ready: boolean;
  cpuPct?: number;
  memPct?: number;
  overcommit?: boolean;
  onClick?: () => void;
}

export function NodeBladesBentoCard({
  title,
  nodes,
  emptyLabel,
  overcommitLabel = '+overcommit',
  className,
}: {
  title: string;
  nodes: MiniNodeBlade[];
  emptyLabel?: string;
  overcommitLabel?: string;
  className?: string;
}) {
  return (
    <div className={cn('flex flex-col justify-center gap-1.5 px-4 py-2.5 lg:col-span-4', className)}>
      <div className="text-[11px] font-medium text-muted-foreground">{title}</div>
      {nodes.length === 0 ? (
        <div className="text-xs text-muted-foreground">{emptyLabel || '—'}</div>
      ) : (
        <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
          {nodes.slice(0, 2).map((node) => {
            const inner = (
              <>
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', node.ready ? 'bg-status-success' : 'bg-status-danger')} />
                  <span className="truncate font-mono text-[11px] font-medium text-foreground">{node.name}</span>
                </div>
                {node.overcommit ? (
                  <span className="shrink-0 rounded border border-status-warning-border bg-status-warning-subtle px-1 py-px font-mono text-[10px] font-medium leading-tight text-status-warning">
                    {overcommitLabel}
                  </span>
                ) : (
                  <span className="shrink-0 font-mono text-[10px] tabular-nums text-muted-foreground">
                    {node.cpuPct ?? 0}%/{node.memPct ?? 0}%
                  </span>
                )}
              </>
            );
            const cls = cn(
              'flex h-7 w-full min-w-0 items-center justify-between gap-1.5 rounded-md border border-border/80 bg-muted/25 px-2 transition-colors',
              node.onClick && 'cursor-pointer hover:border-foreground/25 hover:bg-accent/60',
            );
            return node.onClick ? (
              <button key={node.name} type="button" onClick={node.onClick} className={cls}>
                {inner}
              </button>
            ) : (
              <div key={node.name} className={cls}>
                {inner}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

/**
 * Tiny crisp square replica pip indicator (`aria-hidden` so table cell textContent remains exact for tests).
 */
export function ReplicaPip({
  ready,
  desired,
  updating,
}: {
  ready: number;
  desired: number;
  updating?: boolean;
}) {
  const colorCls =
    desired <= 0
      ? 'bg-muted-foreground/35'
      : ready >= desired && !updating
        ? 'bg-status-success'
        : ready === 0
          ? 'bg-status-danger'
          : 'bg-status-warning';
  return <span aria-hidden="true" className={cn('inline-block h-2 w-2 shrink-0 rounded-[2px]', colorCls)} />;
}
