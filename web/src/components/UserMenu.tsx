import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { LogOut, ChevronsUpDown, UserRound } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { cn } from '../lib/utils';
import { Button } from './ui/button';
import { Avatar, AvatarFallback } from './ui/avatar';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { useStore } from '../store/useStore';
import { ROUTER_CONFIG } from '@/config/router';

export function UserMenu({ isCollapsed = false, variant = 'sidebar' }: { isCollapsed?: boolean; variant?: 'sidebar' | 'header' }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const { currentUser, logout } = useStore(useShallow((s) => ({ currentUser: s.currentUser, logout: s.logout })));
  const displayName = currentUser?.name?.trim() || t('common.guest');
  const email = currentUser?.email?.trim();

  const handleLogout = async () => {
    try {
      await logout();
      navigate(ROUTER_CONFIG.loginPath);
    } catch (error) {
      useStore.getState().addToast({ description: error instanceof Error ? error.message : 'Logout failed', variant: 'destructive' });
    }
  };

  if (variant === 'header') {
    return (
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="sm"
            className="h-8 gap-2 rounded-full border border-border/80 bg-card pl-1 pr-2.5 text-xs font-medium text-foreground shadow-none hover:bg-accent"
          >
            <Avatar className="h-6 w-6 shrink-0 rounded-full">
              <AvatarFallback className="rounded-full bg-primary text-[11px] font-semibold text-primary-foreground uppercase">
                {displayName.charAt(0)}
              </AvatarFallback>
            </Avatar>
            {' '}
            <span className="hidden max-w-[110px] truncate sm:inline">{displayName}</span>
          </Button>
        </PopoverTrigger>
        <PopoverContent side="bottom" align="end" sideOffset={8} className="w-56 overflow-hidden rounded-xl p-1 shadow-[var(--ui-shadow-overlay)]">
          <div className="mb-1 border-b px-3 py-2">
            <p className="truncate text-sm font-semibold">{displayName}</p>
            {email && <p className="mt-0.5 truncate text-[11px] text-muted-foreground">{email}</p>}
          </div>
          <button type="button" onClick={() => { setOpen(false); navigate('/account'); }} className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground transition-colors hover:bg-accent">
            <UserRound className="h-4 w-4 text-muted-foreground" /> {t('rbac.account')}
          </button>
          <button type="button" onClick={() => { setOpen(false); void handleLogout(); }} className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-destructive transition-colors hover:bg-destructive/10">
            <LogOut className="h-4 w-4" /> {t('common.actions.signOut')}
          </button>
        </PopoverContent>
      </Popover>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" className={cn('w-full rounded-xl', isCollapsed ? 'h-10 justify-center px-0' : 'h-12 justify-between px-2.5')}>
          <div className={cn('flex min-w-0 items-center', isCollapsed ? 'justify-center' : 'flex-1 gap-3 text-left')}>
            <Avatar className="h-7 w-7 shrink-0 rounded-full">
              <AvatarFallback className="rounded-full bg-primary text-xs font-bold text-primary-foreground uppercase">{displayName.charAt(0)}</AvatarFallback>
            </Avatar>
            {!isCollapsed && (
              <div className="min-w-0">
                <span className="block truncate text-sm font-bold">{displayName}</span>
                {email && <span className="block truncate text-[11px] text-muted-foreground">{email}</span>}
              </div>
            )}
          </div>
          {!isCollapsed && <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 text-muted-foreground opacity-50" />}
        </Button>
      </PopoverTrigger>
      <PopoverContent side={isCollapsed ? 'right' : 'top'} align={isCollapsed ? 'end' : 'start'} sideOffset={8} className={cn('overflow-hidden rounded-xl p-1 shadow-2xl', isCollapsed ? 'w-48' : 'w-[var(--radix-popover-trigger-width)]')}>
        <div className="mb-1 border-b px-3 py-2">
          <p className="truncate text-sm font-bold">{displayName}</p>
          {email && <p className="mt-0.5 truncate text-[11px] text-muted-foreground">{email}</p>}
        </div>
        <button type="button" onClick={() => { setOpen(false); navigate('/account'); }} className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground transition-colors hover:bg-accent">
          <UserRound className="h-4 w-4 text-muted-foreground" /> {t('rbac.account')}
        </button>
        <button type="button" onClick={() => { setOpen(false); void handleLogout(); }} className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-destructive transition-colors hover:bg-destructive/10">
          <LogOut className="h-4 w-4" /> {t('common.actions.signOut')}
        </button>
      </PopoverContent>
    </Popover>
  );
}
