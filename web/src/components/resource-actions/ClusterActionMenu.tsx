import { useTranslation } from 'react-i18next';
import { MoreHorizontal, Eye, FolderGit2, RefreshCw, Pencil, KeyRound, Power, Sparkles, Trash2 } from 'lucide-react';
import type { Cluster } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';

export function ClusterActionMenu({
  cluster, canWrite, canReadNamespaces, triggerVariant = 'icon',
  onViewDetail, onOpenNamespaces, onDiagnose, onSync, onEdit, onRotateCredential, onToggleEnabled, onRemove,
}: {
  cluster: Cluster; canWrite: boolean; canReadNamespaces: boolean; triggerVariant?: 'icon' | 'button';
  onViewDetail?: (cluster: Cluster) => void; onOpenNamespaces?: (cluster: Cluster) => void;
  onDiagnose?: (cluster: Cluster) => void;
  onSync?: (cluster: Cluster) => void; onEdit: (cluster: Cluster) => void;
  onRotateCredential: (cluster: Cluster) => void; onToggleEnabled: (cluster: Cluster) => void;
  onRemove: (cluster: Cluster) => void;
}) {
  const { t } = useTranslation();
  const showNamespaces = Boolean(onOpenNamespaces && canReadNamespaces && cluster.enabled);
  const showDiagnose = Boolean(onDiagnose && cluster.enabled);
  const showSync = Boolean(onSync && cluster.enabled);
  const hasTopItems = Boolean(onViewDetail) || showNamespaces || showDiagnose || showSync;
  if (!hasTopItems && !canWrite) return null;

  return (
    <ActionMenu
      ariaLabel={t('rbac.moreActions', { name: cluster.name })}
      contentClassName="w-48"
      trigger={triggerVariant === 'button' ? (
        <Button variant="outline" size="sm"><MoreHorizontal className="mr-1.5 h-4 w-4" />{t('clusters.columns.actions')}</Button>
      ) : undefined}
    >
      {onViewDetail && <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => onViewDetail(cluster)}>{t('clusters.actions.viewDetail')}</ActionMenuItem>}
      {showNamespaces && <ActionMenuItem icon={<FolderGit2 className="h-4 w-4" />} onClick={() => onOpenNamespaces!(cluster)}>{t('clusters.actions.openNamespaces')}</ActionMenuItem>}
      {showSync && <ActionMenuItem icon={<RefreshCw className="h-4 w-4" />} onClick={() => onSync!(cluster)}>{t('clusters.actions.syncNow')}</ActionMenuItem>}
      {showDiagnose && <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => onDiagnose!(cluster)}>{t('ai.aiDiagnose')}</ActionMenuItem>}
      {canWrite && (
        <>
          {hasTopItems && <ActionMenuSeparator />}
          <ActionMenuItem icon={<Pencil className="h-4 w-4" />} onClick={() => onEdit(cluster)}>{t('clusters.actions.editMeta')}</ActionMenuItem>
          <ActionMenuItem icon={<KeyRound className="h-4 w-4" />} onClick={() => onRotateCredential(cluster)}>{t('clusters.actions.rotateCredential')}</ActionMenuItem>
          <ActionMenuItem icon={<Power className="h-4 w-4" />} onClick={() => onToggleEnabled(cluster)}>{t(cluster.enabled ? 'clusters.actions.disable' : 'clusters.actions.enable')}</ActionMenuItem>
          <ActionMenuSeparator />
          <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => onRemove(cluster)}>{t('clusters.actions.remove')}</ActionMenuItem>
        </>
      )}
    </ActionMenu>
  );
}
