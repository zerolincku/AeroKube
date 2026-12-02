import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { can, type Kind, type Resource } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { Link } from 'react-router-dom';
import { MoreHorizontal } from 'lucide-react';
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu';

export type ResourceAction = 'detail' | 'edit' | 'assign' | 'scopes' | 'password' | 'delete' | 'status';

export function ResourceActions({
  kind,
  item,
  onAction,
  detail = false,
  navigation = false,
}: {
  kind: Kind;
  item: Resource;
  onAction: (action: ResourceAction, item: Resource) => void;
  detail?: boolean;
  navigation?: boolean;
}) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const writable = can(identity, `rbac.${kind}.write`);
  const builtin = 'builtin' in item && item.builtin;
  const assignable =
    writable && can(identity, kind === 'users' ? 'rbac.roles.read' : 'rbac.permissions.read');
  if (navigation)
    return (
      <div className="flex items-center justify-end gap-1">
        <Button size="sm" variant="ghost" asChild>
          <Link to={`/rbac/${kind}/${item.id}`}>
            {t(writable && !builtin ? 'rbac.edit' : 'rbac.details')}
          </Link>
        </Button>
        {kind !== 'permissions' && assignable && !builtin && (
          <Button size="sm" variant="ghost" asChild>
            <Link to={`/rbac/${kind}/${item.id}?tab=access`}>
              {t(kind === 'users' ? 'rbac.assignRoles' : 'rbac.assignPermissions')}
            </Link>
          </Button>
        )}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              size="icon"
              variant="ghost"
              aria-label={t('rbac.moreActions', {
                name: 'username' in item ? item.username : item.name,
              })}
            >
              <MoreHorizontal className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem asChild>
              <Link to={`/rbac/${kind}/${item.id}`}>{t('rbac.details')}</Link>
            </DropdownMenuItem>
            {kind === 'roles' && can(identity, 'rbac.users.read') && (
              <DropdownMenuItem asChild>
                <Link to={`/rbac/roles/${item.id}/members`}>
                  {t('rbac.memberManagement')}
                </Link>
              </DropdownMenuItem>
            )}
            {kind === 'roles' && can(identity, 'rbac.roles.read') && (
              <DropdownMenuItem onSelect={() => onAction('scopes', item)}>
                {t('rbac.dataScopes')}
              </DropdownMenuItem>
            )}
            {kind === 'roles' && can(identity, 'rbac.roles.read') && (
              <DropdownMenuItem onSelect={() => onAction('scopes', item)}>
                {t('rbac.dataScopes')}
              </DropdownMenuItem>
            )}
            {kind === 'users' && writable && (
              <DropdownMenuItem onSelect={() => onAction('password', item)}>
                {t('rbac.resetPassword')}
              </DropdownMenuItem>
            )}
            {writable && !builtin && item.id !== identity?.user.id && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => onAction('status', item)}>
                  {t(item.enabled ? 'rbac.disableAction' : 'rbac.enableAction')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  className="text-destructive"
                  onSelect={() => onAction('delete', item)}
                >
                  {t('rbac.delete')}
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    );
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        {!detail && (
          <Button size="sm" variant="ghost" onClick={() => onAction('detail', item)}>
            {t('rbac.details')}
          </Button>
        )}
        {kind === 'roles' && can(identity, 'rbac.users.read') && (
          <Button size="sm" variant="outline" asChild>
            <Link to={`/rbac/roles/${item.id}/members`}>
              {t('rbac.memberManagement')}
            </Link>
          </Button>
        )}
        {kind === 'roles' && can(identity, 'rbac.roles.read') && (
          <Button size="sm" variant="outline" onClick={() => onAction('scopes', item)}>
            {t('rbac.dataScopes')}
          </Button>
        )}
        {writable && (
          <Button
            size="sm"
            variant="outline"
            disabled={builtin}
            onClick={() => onAction('edit', item)}
          >
            {t('rbac.edit')}
          </Button>
        )}
        {kind !== 'permissions' && assignable && (
          <Button
            size="sm"
            variant="outline"
            disabled={builtin}
            onClick={() => onAction('assign', item)}
          >
            {t(kind === 'users' ? 'rbac.assignRoles' : 'rbac.assignPermissions')}
          </Button>
        )}
        {writable && !builtin && item.id !== identity?.user.id && (
          <Button size="sm" variant="ghost" onClick={() => onAction('status', item)}>
            {t(item.enabled ? 'rbac.disableAction' : 'rbac.enableAction')}
          </Button>
        )}
        {kind === 'users' && writable && (
          <Button size="sm" variant="ghost" onClick={() => onAction('password', item)}>
            {t('rbac.resetPassword')}
          </Button>
        )}
        {writable && !builtin && item.id !== identity?.user.id && (
          <Button
            size="sm"
            variant="ghost"
            className="text-destructive"
            onClick={() => onAction('delete', item)}
          >
            {t('rbac.delete')}
          </Button>
        )}
      </div>
      {builtin && (
        <p className="max-w-sm text-xs text-muted-foreground">
          {t(
            kind === 'roles' && 'code' in item && item.code === 'superadmin'
              ? 'rbac.superadminHint'
              : 'rbac.builtinHint'
          )}
        </p>
      )}
      {!writable && <p className="text-xs text-muted-foreground">{t('rbac.readOnlyHint')}</p>}
      {writable && kind !== 'permissions' && !assignable && (
        <p className="text-xs text-muted-foreground">{t('rbac.assignmentAccessHint')}</p>
      )}
    </div>
  );
}
