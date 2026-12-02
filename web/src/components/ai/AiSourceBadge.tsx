import { Sparkles, Terminal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';

type AiSourceBadgeProps = {
  source?: string;
  className?: string;
};

export function AiSourceBadge({ source, className }: AiSourceBadgeProps) {
  const { t } = useTranslation();

  if (source === 'ai') {
    return (
      <Badge
        variant="secondary"
        className={cn(
          'inline-flex items-center gap-1 border border-violet-500/30 bg-violet-500/10 px-1.5 py-0 text-[11px] font-medium text-violet-700 dark:text-violet-300',
          className,
        )}
        title={t('ai.audit.aiExecutedHint')}
      >
        <Sparkles className="size-3" />
        AI
      </Badge>
    );
  }

  if (source === 'mcp') {
    return (
      <Badge
        variant="outline"
        className={cn(
          'inline-flex items-center gap-1 border-sky-500/30 bg-sky-500/10 px-1.5 py-0 text-[11px] font-medium text-sky-700 dark:text-sky-300',
          className,
        )}
        title={t('ai.audit.mcpExecutedHint')}
      >
        <Terminal className="size-3" />
        MCP
      </Badge>
    );
  }

  return null;
}
