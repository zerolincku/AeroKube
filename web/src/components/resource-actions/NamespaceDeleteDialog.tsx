import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Input } from '@/components/ui/input';
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent,
  AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog';

function NamespaceDeleteInner({ namespaceName, onClose, onConfirm }: {
  namespaceName: string; onClose: () => void; onConfirm: (name: string) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [typedName, setTypedName] = useState('');
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const canDelete = typedName.trim() === namespaceName && !loading;

  const handleConfirm = async () => {
    if (!canDelete) return;
    setLoading(true);
    setErrorMsg(null);
    try {
      await onConfirm(namespaceName);
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setLoading(false);
    }
  };

  return (
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>{t('namespaces.deleteDialog.title')}</AlertDialogTitle>
        <AlertDialogDescription>{t('namespaces.deleteDialog.description', { name: namespaceName })}</AlertDialogDescription>
      </AlertDialogHeader>
      <div className="space-y-3 py-2">
        <Input value={typedName} onChange={(e) => setTypedName(e.target.value)} placeholder={t('namespaces.deleteDialog.inputPlaceholder', { name: namespaceName })} className="font-mono" autoFocus />
        {errorMsg && (
          <Alert variant="destructive">
            <AlertDescription className="text-xs">{errorMsg}</AlertDescription>
          </Alert>
        )}
      </div>
      <AlertDialogFooter>
        <AlertDialogCancel disabled={loading}>{t('clusters.form.cancel')}</AlertDialogCancel>
        <AlertDialogAction disabled={!canDelete} onClick={(e) => { e.preventDefault(); void handleConfirm(); }} className="bg-destructive text-destructive-foreground hover:bg-destructive/90">
          {t('namespaces.deleteDialog.confirm')}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  );
}

export function NamespaceDeleteDialog({ namespaceName, open, onOpenChange, onConfirm }: {
  namespaceName: string | null; open: boolean; onOpenChange: (open: boolean) => void;
  onConfirm: (name: string) => Promise<void>;
}) {
  if (!namespaceName) return null;
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      {open && <NamespaceDeleteInner key={namespaceName} namespaceName={namespaceName} onClose={() => onOpenChange(false)} onConfirm={onConfirm} />}
    </AlertDialog>
  );
}
