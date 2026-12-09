import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertCircle, LoaderCircle, RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog';
import { ApiRequestError } from '@/api/error';

export function ErrorNotice({ error, retry }: { error?: unknown; retry?: () => void }) {
  const { t } = useTranslation();
  if (!error) return null;
  const requestId = error instanceof ApiRequestError && error.raw && typeof error.raw === 'object' && 'request_id' in error.raw
    ? String(error.raw.request_id) : '';
  return (
    <div role="alert" className="rounded-xl border border-destructive/30 bg-destructive/5 p-4 text-sm text-destructive">
      <div className="flex items-center gap-2">
        <AlertCircle className="size-4 shrink-0" />
        <span>{error instanceof Error ? error.message : String(error)}</span>
      </div>
      {error instanceof ApiRequestError && error.status === 409 && <p className="mt-2">{t('rbac.conflict')}</p>}
      {requestId && <p className="mt-2 font-mono text-xs">{t('rbac.requestId')}: {requestId}</p>}
      {retry && (
        <Button type="button" variant="outline" size="sm" className="mt-3" onClick={retry}>
          <RefreshCw className="size-4" />{t('rbac.retry')}
        </Button>
      )}
    </div>
  );
}

export function PageHeader({ title, description, children, badges }: {
  title: string; description?: string; children?: ReactNode; badges?: ReactNode;
}) {
  return (
    <header className="flex flex-wrap items-start justify-between gap-4">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="break-words text-2xl font-semibold tracking-tight text-balance">{title}</h1>
          {badges}
        </div>
        {description && <p className="mt-2 break-words text-sm text-muted-foreground text-pretty">{description}</p>}
      </div>
      <div className="flex flex-wrap gap-2">{children}</div>
    </header>
  );
}

export function Field({ label, ...props }: React.ComponentProps<typeof Input> & { label: string }) {
  const id = props.id || props.name;
  return (
    <div className="ui-field">
      <Label htmlFor={id}>{label}</Label>
      <Input {...props} id={id} />
    </div>
  );
}

export function Check({ label, checked, onChange, disabled }: {
  label: string; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean;
}) {
  return (
    <label className="flex items-center gap-2 py-2 text-sm">
      <input type="checkbox" className="size-4 accent-primary" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  );
}

export function Modal({ title, children, close, busy = false, description, wide = false }: {
  title: string; children: ReactNode; close: () => void; busy?: boolean; description?: string; wide?: boolean;
}) {
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) close(); }}>
      <DialogContent className={`max-h-[90dvh] overflow-y-auto ${wide ? 'sm:max-w-4xl' : 'sm:max-w-2xl'}`}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description || title}</DialogDescription>
        </DialogHeader>
        {children}
      </DialogContent>
    </Dialog>
  );
}

export function Status({ enabled }: { enabled: boolean }) {
  const { t } = useTranslation();
  return (
    <span className={`inline-flex rounded-full px-2.5 py-1 text-xs font-medium ${enabled ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-muted text-muted-foreground'}`}>
      {t(enabled ? 'rbac.enabled' : 'rbac.disabled')}
    </span>
  );
}

export function Empty({ loading = false }: { loading?: boolean }) {
  const { t } = useTranslation();
  return (
    <div role="status" className="flex min-h-32 items-center justify-center gap-2 text-sm text-muted-foreground">
      {loading && <LoaderCircle className="size-4 animate-spin" />}
      {t(loading ? 'rbac.loading' : 'rbac.empty')}
    </div>
  );
}

export function InlineConfirmBox({ message, busy, onConfirm, onCancel }: {
  message: string; busy: boolean; onConfirm: () => void; onCancel: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="rounded-lg border border-amber-500/40 p-3 text-sm">
      <p>{message}</p>
      <div className="mt-3 flex gap-2">
        <Button disabled={busy} onClick={onConfirm}>{t('rbac.confirm')}</Button>
        <Button variant="outline" disabled={busy} onClick={onCancel}>{t('rbac.cancel')}</Button>
      </div>
    </div>
  );
}
