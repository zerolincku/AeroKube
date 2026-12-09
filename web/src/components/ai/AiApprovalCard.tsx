import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle, Check, CheckCircle2, ChevronDown, ChevronRight, ChevronUp,
  Clock, Loader2, ShieldAlert, Terminal, X, XCircle,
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
  const str = (k: string) => (typeof args[k] === 'string' ? (args[k] as string).trim() : '');
  const raw = (approval.summary || '').trim();
  const title = (raw ? raw.split('·')[0].trim() : '') || approval.tool_name;
  const ns = approval.namespace || str('namespace');
  const node = str('node_name') || str('node');
  const obj = str('pod_name') || str('pod') || str('name') || str('resource_name');
  const target = node || (obj ? (ns ? `${ns} / ${obj}` : obj) : ns);
  const command = str('command') || str('cmd');
  const cleaned = raw.replace(/\s*·\s*(?:cmd|command)=.*$/i, '').replace(/\bnode=/i, '').trim();
  return { title, target, command, compactLabel: target ? `${title} · ${target}` : cleaned || approval.tool_name };
}

export function AiApprovalCard({ approval, onDecide }: AiApprovalCardProps) {
  const { t } = useTranslation();
  const [submitting, setSubmitting] = useState<'approve' | 'reject' | null>(null);
  const [showDetails, setShowDetails] = useState(false);

  const isDestructive = approval.risk_level === 'destructive';
  const display = parseApprovalDisplay(approval);

  const handleClick = async (decision: 'approve' | 'reject') => {
    setSubmitting(decision);
    try { await onDecide(approval.id, decision); } finally { setSubmitting(null); }
  };

  if (approval.status !== 'pending') {
    const ok = approval.status === 'executed' || approval.status === 'approved';
    const Icon = ok ? CheckCircle2 : approval.status === 'expired' ? Clock : XCircle;
    const iconCls = ok ? 'text-emerald-600' : approval.status === 'expired' ? 'text-muted-foreground' : 'text-destructive';
    return (
      <div className="rounded-lg border border-border/70 bg-muted/20 text-xs">
        <button type="button" onClick={() => setShowDetails((v) => !v)} className="flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left transition-colors hover:bg-muted/40">
          <div className="flex min-w-0 items-center gap-1.5">
            <Icon className={cn('h-3.5 w-3.5 shrink-0', iconCls)} />
            <span className="shrink-0 font-medium text-muted-foreground">{t(`ai.approval.status.${approval.status}`)}</span>
            <span className="truncate text-foreground/90">{display.compactLabel}</span>
          </div>
          {showDetails ? <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" /> : <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
        </button>
        {showDetails && (
          <div className="space-y-2 border-t border-border/60 px-3 py-2">
            {display.command && (
              <pre className="max-h-32 overflow-auto rounded-md border border-border/60 bg-background px-2.5 py-1.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-all">{display.command}</pre>
            )}
            <pre className="max-h-40 overflow-auto rounded-md border border-border/60 bg-background p-2 font-mono text-[11px]">{JSON.stringify(approval.args ?? {}, null, 2)}</pre>
            {approval.dry_run_preview && (
              <pre className="max-h-40 overflow-auto rounded-md border border-border/60 bg-background p-2 font-mono text-[11px]">{approval.dry_run_preview}</pre>
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="my-1.5 overflow-hidden rounded-xl border border-border/80 bg-card text-xs shadow-xs">
      <div className="flex items-center justify-between gap-2 border-b border-border/60 bg-muted/30 px-3 py-2">
        <div className="flex min-w-0 items-center gap-1.5">
          {isDestructive
            ? <ShieldAlert className="h-3.5 w-3.5 shrink-0 text-destructive" />
            : <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />}
          <span className="truncate font-medium text-foreground">{display.title}</span>
          {display.target && (
            <span className="max-w-[180px] truncate rounded bg-background/80 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground ring-1 ring-border/60">{display.target}</span>
          )}
        </div>
        <span className={cn('shrink-0 rounded-full px-2 py-0.5 text-[10.5px] font-medium', isDestructive ? 'bg-destructive/10 text-destructive' : 'bg-amber-500/15 text-amber-700 dark:text-amber-400')}>
          {isDestructive ? t('ai.risk.destructive') : t('ai.risk.write')}
        </span>
      </div>

      <div className="space-y-2 px-3 py-2.5">
        {display.command ? (
          <div className="flex items-start gap-2 rounded-lg border border-border/60 bg-muted/40 px-2.5 py-2">
            <Terminal className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
            <pre className="max-h-28 min-w-0 flex-1 overflow-auto font-mono text-[11.5px] leading-relaxed text-foreground/90 whitespace-pre-wrap break-all">{display.command}</pre>
          </div>
        ) : (
          <p className="text-[12.5px] leading-relaxed text-foreground/90">{display.compactLabel}</p>
        )}

        {showDetails && (
          <div className="space-y-2 pt-0.5">
            <pre className="max-h-40 overflow-auto rounded-lg border border-border/60 bg-muted/20 p-2 font-mono text-[11px]">{JSON.stringify(approval.args ?? {}, null, 2)}</pre>
            {approval.dry_run_preview && (
              <div>
                <div className="mb-1 text-[11px] font-medium text-muted-foreground">{t('ai.approval.dryRunPreview')}</div>
                <pre className="max-h-40 overflow-auto rounded-lg border border-border/60 bg-muted/20 p-2 font-mono text-[11px]">{approval.dry_run_preview}</pre>
              </div>
            )}
          </div>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-border/60 bg-muted/15 px-3 py-2">
        <button type="button" className="inline-flex items-center gap-1 text-[11.5px] text-muted-foreground transition-colors hover:text-foreground" onClick={() => setShowDetails((v) => !v)}>
          {showDetails ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
          {showDetails ? t('ai.approval.hideArgs') : t('ai.approval.showArgs')}
        </button>
        <div className="flex items-center gap-1.5">
          {(['reject', 'approve'] as const).map((action) => (
            <Button
              key={action}
              size="sm"
              variant={action === 'reject' ? 'outline' : isDestructive ? 'destructive' : 'default'}
              className="h-7 px-2.5 text-xs"
              disabled={submitting !== null}
              onClick={() => void handleClick(action)}
            >
              {submitting === action ? <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                : action === 'reject' ? <X className="mr-1 h-3.5 w-3.5" /> : <Check className="mr-1 h-3.5 w-3.5" />}
              {t(`ai.approval.${action}`)}
            </Button>
          ))}
        </div>
      </div>
    </div>
  );
}
