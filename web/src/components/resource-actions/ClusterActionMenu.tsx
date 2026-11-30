import { useTranslation } from 'react-i18next';
import {
  MoreHorizontal,
  Eye,
  FolderGit2,
  RefreshCw,
  Pencil,
  KeyRound,
  Power,
  Trash2,
} from 'lucide-react';
import type { Cluster } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

interface ClusterActionMenuProps {
  cluster: Cluster;
  canWrite: boolean;
  canReadNamespaces: boolean;
  triggerVariant?: 'icon' | 'button';
  onViewDetail?: (cluster: Cluster) => void;
  onOpenNamespaces: (cluster: Cluster) => void;
  onSync: (cluster: Cluster) => void;
  onEdit: (cluster: Cluster) => void;
  onRotateCredential: (cluster: Cluster) => void;
  onToggleEnabled: (cluster: Cluster) => void;
  onRemove: (cluster: Cluster) => void;
}

export function ClusterActionMenu({
  cluster,
  canWrite,
  canReadNamespaces,
  triggerVariant = 'icon',
  onViewDetail,
  onOpenNamespaces,
  onSync,
  onEdit,
  onRotateCredential,
  onToggleEnabled,
  onRemove,
}: ClusterActionMenuProps) {
  const { t } = useTranslation();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        {triggerVariant === 'button' ? (
          <Button variant="outline" size="sm">
            <MoreHorizontal className="mr-1.5 h-4 w-4" />
            {t('clusters.columns.actions')}
          </Button>
        ) : (
          <Button
            variant="ghost"
            size="icon"
            className="h-8 w-8"
            aria-label={t('rbac.moreActions', { name: cluster.name })}
          >
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        {onViewDetail && (
          <DropdownMenuItem onClick={() => onViewDetail(cluster)}>
            <Eye className="mr-2 h-4 w-4" />
            {t('clusters.actions.viewDetail')}
          </DropdownMenuItem>
        )}
        {canReadNamespaces && cluster.enabled && (
          <DropdownMenuItem onClick={() => onOpenNamespaces(cluster)}>
            <FolderGit2 className="mr-2 h-4 w-4" />
            {t('clusters.actions.openNamespaces')}
          </DropdownMenuItem>
        )}
        {cluster.enabled && (
          <DropdownMenuItem onClick={() => onSync(cluster)}>
            <RefreshCw className="mr-2 h-4 w-4" />
            {t('clusters.actions.syncNow')}
          </DropdownMenuItem>
        )}
        {canWrite && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => onEdit(cluster)}>
              <Pencil className="mr-2 h-4 w-4" />
              {t('clusters.actions.editMeta')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => onRotateCredential(cluster)}>
              <KeyRound className="mr-2 h-4 w-4" />
              {t('clusters.actions.rotateCredential')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => onToggleEnabled(cluster)}>
              <Power className="mr-2 h-4 w-4" />
              {cluster.enabled ? t('clusters.actions.disable') : t('clusters.actions.enable')}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              className="text-destructive focus:text-destructive"
              onClick={() => onRemove(cluster)}
            >
              <Trash2 className="mr-2 h-4 w-4" />
              {t('clusters.actions.remove')}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
