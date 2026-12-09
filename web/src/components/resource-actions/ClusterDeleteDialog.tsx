import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import type { Cluster } from '@/api/modules/clusters';
import { Alert, AlertDescription } from '@/components/ui/alert';
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent,
  AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog';

export function ClusterDeleteDialog({ cluster, open, onOpenChange, onConfirm }: {
  cluster: Cluster | null; open: boolean; onOpenChange: (open: boolean) => void;
  onConfirm: (cluster: Cluster) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  if (!cluster) return null;

  const handleConfirm = async () => {
    setLoading(true);
    setErrorMsg(null);
    try {
      await onConfirm(cluster);
      onOpenChange(false);
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setLoading(false);
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={(next) => { if (!loading) { if (!next) setErrorMsg(null); onOpenChange(next); } }}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('clusters.deleteDialog.title')}</AlertDialogTitle>
          <AlertDialogDescription>{t('clusters.deleteDialog.description', { name: cluster.name, code: cluster.code })}</AlertDialogDescription>
        </AlertDialogHeader>
        {errorMsg && (
          <Alert variant="destructive">
            <AlertDescription className="text-xs">{errorMsg}</AlertDescription>
          </Alert>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={loading}>{t('clusters.form.cancel')}</AlertDialogCancel>
          <AlertDialogAction disabled={loading} onClick={(e) => { e.preventDefault(); void handleConfirm(); }} className="bg-destructive text-destructive-foreground hover:bg-destructive/90">
            {t('clusters.deleteDialog.confirm')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
