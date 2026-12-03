import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Clock,
  Loader2,
  ShieldAlert,
  Terminal,
  X,
  XCircle,
} from 'lucide-react';
import type { AIApproval } from '@/api/modules/ai';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type AiApprovalCardProps = {
  approval: AIApproval;
  onDecide: (approvalId: string, decision: 'approve' | 'reject', reason?: string) => Promise<void>;
};

function parseApprovalDisplay(approval: AIApproval) {
  const args = (approval.args ?? {}) as Record<string, unknown>;
  const str = (key: string) => (typeof args[key] === 'string' ? (args[key] as string).trim() : '');

  const rawSummary = (approval.summary || '').trim();
  const title = rawSummary ? rawSummary.split('·')[0].trim() : approval.tool_name;

  const ns = approval.namespace || str('namespace');
  const nodeName = str('node_name') || str('node');
  const podName = str('pod_name') || str('pod');
  const resourceName = str('name') || str('resource_name');

  let target = '';
  if (nodeName) {
    target = nodeName;
  } else if (podName) {
    target = ns ? `${ns} / ${podName}` : podName;
  } else if (resourceName) {
    target = ns ? `${ns} / ${resourceName}` : resourceName;
  } else if (ns) {
    target = ns;
  }

  const command = str('command') || str('cmd');
  const cleanedSummary = rawSummary
    .replace(/\s*·\s*(?:cmd|command)=.*$/i, '')
    .replace(/\bnode=/i, '')
    .trim();

  return {
    title: title || approval.tool_name,
    target,
    command,
    compactLabel: target ? `${title} · ${target}` : cleanedSummary || approval.tool_name,
  };
}

export function AiApprovalCard({ approval, onDecide }: AiApprovalCardProps) {
  const { t } = useTranslation();
  const [submitting, setSubmitting] = useState<'approve' | 'reject' | null>(null);
  const [showDetails, setShowDetails] = useState(false);

  const isPending = approval.status === 'pending';
  const isDestructive = approval.risk_level === 'destructive';
  const display = parseApprovalDisplay(approval);

  const handleClick = async (decision: 'approve' | 'reject') => {
    setSubmitting(decision);
    try {
      await onDecide(approval.id, decision);
    } finally {
      setSubmitting(null);
    }
  };

  // 已处理的审批折叠为紧凑单行状态条，按时间线展示，点击可展开参数详情
  if (!isPending) {
    const isSuccess = approval.status === 'executed' || approval.status === 'approved';
    const isExpired = approval.status === 'expired';
    return (
      <div className="rounded-lg border border-border/70 bg-muted/20 text-xs">
        <button
          type="button"
          onClick={() => setShowDetails((prev) => !prev)}
          className="flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left transition-colors hover:bg-muted/40"
        >
          <div className="flex min-w-0 items-center gap-1.5">
            {isSuccess ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
            ) : isExpired ? (
              <Clock className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
            ) : (
              <XCircle className="h-3.5 w-3.5 shrink-0 text-destructive" />
            )}
            <span className="shrink-0 font-medium text-muted-foreground">
              {t(`ai.approval.status.${approval.status}`)}
            </span>
            <span className="truncate text-foreground/90">{display.compactLabel}</span>
          </div>
          {showDetails ? (
            <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          )}
        </button>
        {showDetails && (
          <div className="space-y-2 border-t border-border/60 px-3 py-2">
            {display.command && (
              <pre className="max-h-32 overflow-auto rounded-md border border-border/60 bg-background px-2.5 py-1.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-all">
                {display.command}
              </pre>
            )}
            <pre className="max-h-40 overflow-auto rounded-md border border-border/60 bg-background p-2 font-mono text-[11px]">
              {JSON.stringify(approval.args ?? {}, null, 2)}
            </pre>
            {approval.dry_run_preview && (
              <pre className="max-h-40 overflow-auto rounded-md border border-border/60 bg-background p-2 font-mono text-[11px]">
                {approval.dry_run_preview}
              </pre>
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="my-1.5 overflow-hidden rounded-xl border border-border/80 bg-card text-xs shadow-xs">
      {/* 顶部标题栏：操作名称 + 目标对象 + 风险等级软标签 */}
      <div className="flex items-center justify-between gap-2 border-b border-border/60 bg-muted/30 px-3 py-2">
        <div className="flex min-w-0 items-center gap-1.5">
          {isDestructive ? (
            <ShieldAlert className="h-3.5 w-3.5 shrink-0 text-destructive" />
          ) : (
            <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
          )}
          <span className="truncate font-medium text-foreground">{display.title}</span>
          {display.target && (
            <span className="max-w-[180px] truncate rounded bg-background/80 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground ring-1 ring-border/60">
              {display.target}
            </span>
          )}
        </div>
        <span
          className={cn(
            'shrink-0 rounded-full px-2 py-0.5 text-[10.5px] font-medium',
            isDestructive
              ? 'bg-destructive/10 text-destructive'
              : 'bg-amber-500/15 text-amber-700 dark:text-amber-400',
          )}
        >
          {isDestructive ? t('ai.risk.destructive') : t('ai.risk.write')}
        </span>
      </div>

      {/* 主体：命令行代码块 / 操作摘要 + 可展开的完整参数 */}
      <div className="space-y-2 px-3 py-2.5">
        {display.command ? (
          <div className="flex items-start gap-2 rounded-lg border border-border/60 bg-muted/40 px-2.5 py-2">
            <Terminal className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
            <pre className="max-h-28 min-w-0 flex-1 overflow-auto font-mono text-[11.5px] leading-relaxed text-foreground/90 whitespace-pre-wrap break-all">
              {display.command}
            </pre>
          </div>
        ) : (
          <p className="text-[12.5px] leading-relaxed text-foreground/90">{display.compactLabel}</p>
        )}

        {showDetails && (
          <div className="space-y-2 pt-0.5">
            <pre className="max-h-40 overflow-auto rounded-lg border border-border/60 bg-muted/20 p-2 font-mono text-[11px]">
              {JSON.stringify(approval.args ?? {}, null, 2)}
            </pre>
            {approval.dry_run_preview && (
              <div>
                <div className="mb-1 text-[11px] font-medium text-muted-foreground">
                  {t('ai.approval.dryRunPreview')}
                </div>
                <pre className="max-h-40 overflow-auto rounded-lg border border-border/60 bg-muted/20 p-2 font-mono text-[11px]">
                  {approval.dry_run_preview}
                </pre>
              </div>
            )}
          </div>
        )}
      </div>

      {/* 底部操作栏：左侧参数展开，右侧驳回 / 批准执行 */}
      <div className="flex items-center justify-between gap-2 border-t border-border/60 bg-muted/15 px-3 py-2">
        <button
          type="button"
          className="inline-flex items-center gap-1 text-[11.5px] text-muted-foreground transition-colors hover:text-foreground"
          onClick={() => setShowDetails((prev) => !prev)}
        >
          {showDetails ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
          {showDetails ? t('ai.approval.hideArgs') : t('ai.approval.showArgs')}
        </button>

        <div className="flex items-center gap-1.5">
          <Button
            size="sm"
            variant="outline"
            className="h-7 px-2.5 text-xs"
            disabled={submitting !== null}
            onClick={() => void handleClick('reject')}
          >
            {submitting === 'reject' ? (
              <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
            ) : (
              <X className="mr-1 h-3.5 w-3.5" />
            )}
            {t('ai.approval.reject')}
          </Button>
          <Button
            size="sm"
            variant={isDestructive ? 'destructive' : 'default'}
            className="h-7 px-2.5 text-xs"
            disabled={submitting !== null}
            onClick={() => void handleClick('approve')}
          >
            {submitting === 'approve' ? (
              <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
            ) : (
              <Check className="mr-1 h-3.5 w-3.5" />
            )}
            {t('ai.approval.approve')}
          </Button>
        </div>
      </div>
    </div>
  );
}
