import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertTriangle, Check, ChevronDown, ChevronUp, Loader2, ShieldAlert, X } from 'lucide-react';
import type { AIApproval } from '@/api/modules/ai';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type AiApprovalCardProps = {
  approval: AIApproval;
  onDecide: (approvalId: string, decision: 'approve' | 'reject', reason?: string) => Promise<void>;
};

export function AiApprovalCard({ approval, onDecide }: AiApprovalCardProps) {
  const { t } = useTranslation();
  const [submitting, setSubmitting] = useState<'approve' | 'reject' | null>(null);
  const [showDetails, setShowDetails] = useState(false);

  const isPending = approval.status === 'pending';
  const isDestructive = approval.risk_level === 'destructive';

  const handleClick = async (decision: 'approve' | 'reject') => {
    setSubmitting(decision);
    try {
      await onDecide(approval.id, decision);
    } finally {
      setSubmitting(null);
    }
  };

  return (
    <div
      className={cn(
        'my-2 rounded-lg border p-3 text-xs shadow-xs',
        isPending
          ? isDestructive
            ? 'border-destructive/40 bg-destructive/5'
            : 'border-amber-500/40 bg-amber-500/5'
          : 'border-border bg-muted/30',
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center gap-1.5 font-medium">
          {isDestructive ? (
            <ShieldAlert className="h-4 w-4 shrink-0 text-destructive" />
          ) : (
            <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
          )}
          <span>{t('ai.approval.cardTitle')}</span>
          <Badge variant={isDestructive ? 'destructive' : 'secondary'} className="text-[10px]">
            {isDestructive ? t('ai.risk.destructive') : t('ai.risk.write')}
          </Badge>
        </div>
        <Badge variant="outline" className="text-[10px]">
          {t(`ai.approval.status.${approval.status}`)}
        </Badge>
      </div>

      <p className="mt-2 font-medium text-foreground">{approval.summary || approval.tool_name}</p>
      <div className="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
        <code className="rounded bg-muted px-1.5 py-0.5 font-mono">{approval.tool_name}</code>
        {approval.namespace && (
          <span>
            NS: <code className="font-mono">{approval.namespace}</code>
          </span>
        )}
      </div>

      <button
        type="button"
        className="mt-2 inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
        onClick={() => setShowDetails((prev) => !prev)}
      >
        {showDetails ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
        {showDetails ? t('ai.approval.hideArgs') : t('ai.approval.showArgs')}
      </button>

      {showDetails && (
        <div className="mt-2 space-y-2">
          <pre className="max-h-40 overflow-auto rounded border bg-background p-2 font-mono text-[11px]">
            {JSON.stringify(approval.args ?? {}, null, 2)}
          </pre>
          {approval.dry_run_preview && (
            <div>
              <div className="mb-1 text-[11px] font-medium text-muted-foreground">
                {t('ai.approval.dryRunPreview')}
              </div>
              <pre className="max-h-40 overflow-auto rounded border bg-background p-2 font-mono text-[11px]">
                {approval.dry_run_preview}
              </pre>
            </div>
          )}
        </div>
      )}

      {isPending && (
        <div className="mt-3 flex items-center justify-end gap-2">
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
      )}
    </div>
  );
}
