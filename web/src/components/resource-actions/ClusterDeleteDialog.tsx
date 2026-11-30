import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Cluster } from '@/api/modules/clusters';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';

interface ClusterDeleteDialogProps {
  cluster: Cluster | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (cluster: Cluster) => Promise<void>;
}

export function ClusterDeleteDialog({
  cluster,
  open,
  onOpenChange,
  onConfirm,
}: ClusterDeleteDialogProps) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);

  if (!cluster) return null;

  const handleConfirm = async () => {
    setLoading(true);
    try {
      await onConfirm(cluster);
      onOpenChange(false);
    } finally {
      setLoading(false);
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('clusters.deleteDialog.title')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('clusters.deleteDialog.description', { name: cluster.name, code: cluster.code })}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={loading}>{t('clusters.form.cancel')}</AlertDialogCancel>
          <AlertDialogAction
            disabled={loading}
            onClick={(e) => {
              e.preventDefault();
              void handleConfirm();
            }}
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
          >
            {t('clusters.deleteDialog.confirm')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
