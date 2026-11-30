import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { LogOut, ChevronsUpDown } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { cn } from '../lib/utils';
import { Button } from './ui/button';
import { Avatar, AvatarFallback } from './ui/avatar';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { useStore } from '../store/useStore';
import { ROUTER_CONFIG } from '@/config/router';

interface UserMenuProps {
    isCollapsed: boolean;
}

export function UserMenu({ isCollapsed }: UserMenuProps) {
    const { t } = useTranslation();
    const navigate = useNavigate();

    const { currentUser, logout } = useStore(
        useShallow((store) => ({
            currentUser: store.currentUser,
            logout: store.logout,
        })),
    );

    const displayName = currentUser?.name?.trim() || t('common.guest');
    const email = currentUser?.email?.trim();

    const handleLogout = async () => {
        try {
            await logout();
            navigate(ROUTER_CONFIG.loginPath);
        } catch (error) {
            useStore.getState().addToast({
                description: error instanceof Error ? error.message : 'Logout failed',
                variant: 'destructive',
            });
        }
    };

    return (
        <Popover>
            <PopoverTrigger asChild>
                <Button
                    variant="ghost"
                    className={cn(
                        'w-full rounded-xl',
                        isCollapsed
                            ? 'h-10 px-0 justify-center'
                            : 'h-12 px-2.5 justify-between',
                    )}
                >
                    <div className={cn('flex items-center min-w-0', isCollapsed ? 'justify-center' : 'gap-3 flex-1 text-left')}>
                        <Avatar className="rounded-full shrink-0 h-7 w-7">
                            <AvatarFallback className="rounded-full bg-primary text-primary-foreground font-bold text-xs uppercase">
                                {displayName.charAt(0)}
                            </AvatarFallback>
                        </Avatar>
                        {!isCollapsed && (
                            <div className="min-w-0">
                                <span className="block text-sm font-bold truncate">{displayName}</span>
                                {email && <span className="block text-[11px] text-muted-foreground truncate">{email}</span>}
                            </div>
                        )}
                    </div>
                    {!isCollapsed && <ChevronsUpDown className="ml-2 h-4 w-4 text-muted-foreground opacity-50 shrink-0" />}
                </Button>
            </PopoverTrigger>

            <PopoverContent
                side={isCollapsed ? 'right' : 'top'}
                align={isCollapsed ? 'end' : 'start'}
                sideOffset={8}
                className={cn(
                    'rounded-xl p-1 shadow-2xl overflow-hidden',
                    isCollapsed ? 'w-48' : 'w-[var(--radix-popover-trigger-width)]',
                )}
            >
                <div className="px-3 py-2 border-b mb-1">
                    <p className="text-sm font-bold truncate">{displayName}</p>
                    {email && <p className="text-[11px] text-muted-foreground mt-0.5 truncate">{email}</p>}
                </div>
                <button
                    type="button"
                    onClick={handleLogout}
                    className="flex w-full items-center gap-2 px-3 py-2 text-sm text-destructive hover:bg-destructive/10 rounded-md transition-colors"
                >
                    <LogOut className="h-4 w-4" /> {t('common.actions.signOut')}
                </button>
            </PopoverContent>
        </Popover>
    );
}
