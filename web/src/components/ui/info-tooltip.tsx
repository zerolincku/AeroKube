import type { ReactNode } from 'react';
import { CircleHelp } from 'lucide-react';
import { cn } from '@/lib/utils';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';

/**
 * 轻量悬浮提示图标，避免把冗长说明堆砌在表头或字段标题里。
 */
export function InfoTooltip({
  content,
  className,
}: {
  content: ReactNode;
  className?: string;
}) {
  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip>
        <TooltipTrigger asChild>
          <button
            type="button"
            className={cn(
              'inline-flex size-3.5 shrink-0 items-center justify-center rounded-full text-muted-foreground/75 transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
              className,
            )}
            aria-label={typeof content === 'string' ? content : undefined}
          >
            <CircleHelp className="size-3.5" />
          </button>
        </TooltipTrigger>
        <TooltipContent side="top" sideOffset={4} className="max-w-xs text-left leading-relaxed">
          {content}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

/**
 * 精简标题 + 可选悬浮提示图标组合，用于表头、KPI 标题与详情键名。
 */
export function LabelWithTooltip({
  label,
  tooltip,
  className,
}: {
  label: ReactNode;
  tooltip?: ReactNode;
  className?: string;
}) {
  return (
    <span className={cn('inline-flex items-center gap-1', className)}>
      <span>{label}</span>
      {tooltip && <InfoTooltip content={tooltip} />}
    </span>
  );
}
