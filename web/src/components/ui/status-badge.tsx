import { cn } from '@/lib/utils';

type StatusVariant = 'success' | 'warning' | 'danger' | 'neutral';

const VARIANT_CLASSES: Record<StatusVariant, string> = {
  success: 'text-status-success',
  warning: 'text-status-warning',
  danger: 'text-status-danger',
  neutral: 'text-muted-foreground',
};

const PILL_VARIANT_CLASSES: Record<StatusVariant, string> = {
  success: 'border border-status-success-border bg-status-success-subtle text-status-success',
  warning: 'border border-status-warning-border bg-status-warning-subtle text-status-warning',
  danger: 'border border-status-danger-border bg-status-danger-subtle text-status-danger',
  neutral: 'border border-border bg-muted text-muted-foreground',
};

const STATUS_VARIANT_MAP: Record<string, StatusVariant> = {
  online: 'success',
  active: 'success',
  enabled: 'success',
  running: 'success',
  healthy: 'success',
  ready: 'success',
  succeeded: 'success',
  success: 'success',
  completed: 'success',
  deployed: 'success',
  approved: 'success',
  normal: 'success',
  maintenance: 'warning',
  paused: 'warning',
  inactive: 'warning',
  degraded: 'warning',
  terminating: 'warning',
  updating: 'warning',
  progressing: 'warning',
  pending: 'warning',
  pending_approval: 'warning',
  building: 'warning',
  locked: 'warning',
  retiring: 'warning',
  containercreating: 'warning',
  podinitializing: 'warning',
  warning: 'warning',
  offline: 'danger',
  error: 'danger',
  down: 'danger',
  unreachable: 'danger',
  unhealthy: 'danger',
  notready: 'danger',
  failed: 'danger',
  failure: 'danger',
  rejected: 'danger',
  suspended: 'danger',
  expired: 'danger',
  revoked: 'danger',
  oomkilled: 'danger',
  evicted: 'danger',
  crashloopbackoff: 'danger',
  imagepullbackoff: 'danger',
  errimagepull: 'danger',
  createcontainerconfigerror: 'danger',
  disabled: 'neutral',
  stopped: 'neutral',
  canceled: 'neutral',
  cancelled: 'neutral',
  unknown: 'neutral',
};

function getStatusVariant(status: string): StatusVariant {
  const key = status.toLowerCase();
  if (STATUS_VARIANT_MAP[key]) {
    return STATUS_VARIANT_MAP[key];
  }
  if (key.startsWith('exitcode:')) {
    return 'danger';
  }
  if (key.startsWith('init:')) {
    if (
      key.includes('err') ||
      key.includes('crash') ||
      key.includes('fail') ||
      key.includes('imagepull') ||
      key.includes('exitcode:') ||
      key.includes('oom')
    ) {
      return 'danger';
    }
    return 'warning';
  }
  return 'neutral';
}

export interface StatusBadgeProps {
  status: string;
  label?: string;
  dot?: boolean;
  className?: string;
}

export function StatusBadge({ status, label, dot = false, className }: StatusBadgeProps) {
  const variant = getStatusVariant(status);
  const displayText = label ?? status;

  return (
    <span
      data-slot="status-badge"
      data-status={variant}
      className={cn(
        'inline-flex items-center gap-1.5 whitespace-nowrap text-xs font-medium',
        dot ? VARIANT_CLASSES[variant] : cn('rounded-md px-2 py-0.5', PILL_VARIANT_CLASSES[variant]),
        className,
      )}
    >
      {dot && (
        <span
          aria-hidden="true"
          className={cn(
            'h-1.5 w-1.5 rounded-full',
            variant === 'success' && 'bg-status-success',
            variant === 'warning' && 'bg-status-warning',
            variant === 'danger' && 'bg-status-danger',
            variant === 'neutral' && 'bg-muted-foreground',
          )}
        />
      )}
      {displayText}
    </span>
  );
}
