import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge } from '@/components/ui/truncated-tooltip';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';

interface K8sLabelsCellProps {
  labels?: Record<string, string> | null;
  maxVisible?: number;
}

/**
 * Kubernetes 标签单元格：默认展示前 N 个标签，超出部分以 +N 徽标折叠，
 * 鼠标悬停或键盘聚焦时弹出悬浮卡片展示完整标签明细。
 */
export function K8sLabelsCell({ labels, maxVisible = 2 }: K8sLabelsCellProps) {
  const { t } = useTranslation();
  const entries = Object.entries(labels || {});

  if (entries.length === 0) {
    return <span className="text-xs text-muted-foreground">—</span>;
  }

  const visibleEntries = entries.slice(0, maxVisible);
  const hiddenCount = entries.length - visibleEntries.length;

  return (
    <div className="flex w-full max-w-[min(100%,260px)] min-w-0 flex-wrap items-center gap-1.5">
      {visibleEntries.map(([k, v]) => (
        <TruncatedBadge
          key={k}
          text={`${k}=${v}`}
          className="max-w-[min(100%,180px)] font-mono text-[10px] font-normal"
        />
      ))}
      {hiddenCount > 0 && (
        <HoverCard openDelay={80} closeDelay={120}>
          <HoverCardTrigger asChild>
            <button
              type="button"
              aria-label={t('namespaces.allLabelsCount', { count: entries.length })}
              className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              +{hiddenCount}
            </button>
          </HoverCardTrigger>
          <HoverCardContent
            align="start"
            className="w-80 space-y-2.5 p-3 shadow-[var(--ui-shadow-overlay)]"
          >
            <div className="flex items-center justify-between border-b pb-1.5">
              <span className="text-xs font-semibold text-foreground">
                {t('namespaces.allLabelsCount', { count: entries.length })}
              </span>
            </div>
            <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5">
              {entries.map(([k, v]) => (
                <Badge
                  key={k}
                  variant="secondary"
                  className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal"
                >
                  <span className="text-muted-foreground">{k}=</span>
                  <span className="font-medium text-foreground">{v}</span>
                </Badge>
              ))}
            </div>
          </HoverCardContent>
        </HoverCard>
      )}
    </div>
  );
}
