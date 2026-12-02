import { useState, useEffect, useMemo } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useStore } from '@/store/useStore';
import {
    ChevronRight,
    Check,
    Search,
    Box,
} from 'lucide-react';
import { cn } from '../lib/utils';
import { visibleRoutes, type RouteConfig } from '../lib/routes';
import { BrandMark } from './BrandMark';
import {
    Sidebar as SidebarRoot,
    SidebarContent,
    SidebarFooter,
    SidebarHeader,
    SidebarMenu,
    SidebarMenuButton,
    SidebarMenuItem,
    SidebarMenuSub,
    SidebarMenuSubButton,
    SidebarMenuSubItem,
    useSidebar,
} from './ui/sidebar';

import { ThemePicker } from './ThemePicker';
import { UserMenu } from './UserMenu';
import { CommandPalette } from './CommandPalette';
import { useKeyboardShortcut } from '../hooks/use-keyboard-shortcut';

export default function Sidebar() {
    const { t } = useTranslation();
    const identity = useStore(state => state.identity);
    const navRoutes = useMemo(() => visibleRoutes(identity), [identity]);
    const location = useLocation();
    const { state, setOpenMobile } = useSidebar();
    const isCollapsed = state === 'collapsed';

    const [menuState, setMenuState] = useState<{ pathname: string; expanded: string[] }>(() => ({
        pathname: location.pathname,
        expanded: navRoutes
            .filter(
                (item) =>
                    item.children &&
                    (location.pathname === item.path ||
                        item.children.some((child) => location.pathname === child.path)),
            )
            .map((item) => item.path),
    }));
    const [collapsedMenuPath, setCollapsedMenuPath] = useState<string | null>(null);

    const [isSearchOpen, setIsSearchOpen] = useState(false);

    const matchingParentPaths = navRoutes
        .filter(
            (item) =>
                item.children &&
                (location.pathname === item.path ||
                    item.children.some((child) => location.pathname === child.path)),
        )
        .map((item) => item.path);

    const expandedMenus =
        menuState.pathname === location.pathname
            ? menuState.expanded
            : Array.from(new Set([...menuState.expanded, ...matchingParentPaths]));

    const getRouteLabel = (route: RouteConfig) => t(route.labelKey, { defaultValue: route.label });

    const openSearch = () => {
        setIsSearchOpen(true);
    };

    const closeSearch = () => {
        setIsSearchOpen(false);
    };

    const toggleMenu = (key: string) => {
        if (isCollapsed) {
            setCollapsedMenuPath((prev) => (prev === key ? null : key));
            return;
        }
        setCollapsedMenuPath(null);
        setMenuState((prev) => {
            const baseExpanded =
                prev.pathname === location.pathname
                    ? prev.expanded
                    : Array.from(new Set([...prev.expanded, ...matchingParentPaths]));
            const nextExpanded = baseExpanded.includes(key)
                ? baseExpanded.filter((item) => item !== key)
                : [...baseExpanded, key];
            return { pathname: location.pathname, expanded: nextExpanded };
        });
    };

    useKeyboardShortcut('k', openSearch, { ctrlOrMetaKey: true, preventDefault: true });

    useEffect(() => {
        if (!collapsedMenuPath) return;
        const handleClick = (e: MouseEvent) => {
            const target = e.target as HTMLElement | null;
            if (!target?.closest('[data-collapsed-menu-root="true"]')) {
                setCollapsedMenuPath(null);
            }
        };
        document.addEventListener('mousedown', handleClick);
        return () => document.removeEventListener('mousedown', handleClick);
    }, [collapsedMenuPath]);

    return (
        <>
            <SidebarRoot collapsible="icon" variant="sidebar" className="border-r">
                <SidebarHeader className="px-3 pt-3 pb-2 group-data-[collapsible=icon]:px-2 group-data-[collapsible=icon]:pt-3">
                    <SidebarMenu>
                        <SidebarMenuItem>
                            <SidebarMenuButton
                                size="lg"
                                className="h-11 gap-2.5 px-2 text-sidebar-foreground hover:bg-transparent active:bg-transparent group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0"
                            >
                                <BrandMark size="md" className="group-data-[collapsible=icon]:h-7 group-data-[collapsible=icon]:w-7" />
                                <div className="flex flex-col leading-none group-data-[collapsible=icon]:hidden">
                                    <span className="text-[16px] font-bold tracking-tight whitespace-nowrap">{t('app.brand')}</span>
                                    <span className="mt-1 text-[10px] font-medium text-sidebar-foreground/55 whitespace-nowrap">{t('app.platformTag')}</span>
                                </div>
                            </SidebarMenuButton>
                        </SidebarMenuItem>

                        <SidebarMenuItem className="mt-2.5 group-data-[collapsible=icon]:mt-2">
                            <SidebarMenuButton
                                onClick={openSearch}
                                tooltip={t('sidebar.quickSearch')}
                                className="h-9 gap-2 rounded-lg border border-sidebar-border/80 bg-background/80 px-2.5 text-xs text-sidebar-foreground/75 shadow-none hover:bg-background hover:text-sidebar-foreground dark:bg-sidebar-accent/35 dark:hover:bg-sidebar-accent/60 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:px-0"
                            >
                                <Search className="h-4 w-4 shrink-0 text-sidebar-foreground/65" />
                                <span className="whitespace-nowrap truncate font-medium group-data-[collapsible=icon]:hidden">{t('sidebar.quickSearchPlaceholder')}</span>
                                <span className="ml-auto rounded border border-sidebar-border bg-sidebar px-1.5 py-0.5 text-[10px] text-sidebar-foreground/60 font-mono group-data-[collapsible=icon]:hidden">⌘K</span>
                            </SidebarMenuButton>
                        </SidebarMenuItem>
                    </SidebarMenu>
                </SidebarHeader>

                <SidebarContent className="px-2.5 pb-2 group-data-[collapsible=icon]:px-2">
                    {(['workspace', 'infra', 'workloads', 'extensions', 'resources', 'storage', 'governance'] as const).map((groupKey) => {
                        const groupRoutes = navRoutes.filter((r) => (r.group ?? 'governance') === groupKey);
                        if (groupRoutes.length === 0) return null;
                        return (
                            <div key={groupKey} className="mb-1">
                                <div className="px-2.5 pt-3 pb-1 text-[11px] font-semibold tracking-wider text-sidebar-foreground/45 uppercase group-data-[collapsible=icon]:hidden">
                                    {t(`sidebar.groups.${groupKey}` as const)}
                                </div>
                                <SidebarMenu>
                                    {groupRoutes.map((item) => {
                                        const Icon = item.icon || Box;
                                        const isExpanded = expandedMenus.includes(item.path) && !isCollapsed;
                                        const isActiveParent = item.children
                                            ? location.pathname === item.path || item.children.some((child) => location.pathname === child.path)
                                            : false;
                                        const itemLabel = getRouteLabel(item);

                                        if (item.children) {
                                            return (
                                                <SidebarMenuItem key={item.path} data-collapsed-menu-root="true">
                                                    <SidebarMenuButton
                                                        onClick={() => toggleMenu(item.path)}
                                                        isActive={isActiveParent}
                                                        tooltip={itemLabel}
                                                        className="relative h-9 rounded-lg px-2.5 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:px-0 data-[active=true]:bg-primary/10 data-[active=true]:text-primary data-[active=true]:font-medium data-[active=true]:before:absolute data-[active=true]:before:left-0 data-[active=true]:before:top-2 data-[active=true]:before:bottom-2 data-[active=true]:before:w-[3px] data-[active=true]:before:rounded-full data-[active=true]:before:bg-primary"
                                                    >
                                                        <Icon className={cn('h-[17px] w-[17px] shrink-0', isActiveParent && 'text-primary')} />
                                                        <span className="truncate">{itemLabel}</span>
                                                        <ChevronRight className={cn('ml-auto h-4 w-4 transition-transform group-data-[collapsible=icon]:hidden', isExpanded && 'rotate-90', isActiveParent && 'text-primary')} />
                                                    </SidebarMenuButton>

                                                    <SidebarMenuSub className={cn('mx-4 my-1 border-l border-sidebar-border/80 px-2.5 py-1', !isExpanded && 'hidden')}>
                                                        {item.children.map((child) => {
                                                            const childLabel = getRouteLabel(child);
                                                            const isChildActive = location.pathname === child.path;
                                                            return (
                                                                <SidebarMenuSubItem key={child.path}>
                                                                    <SidebarMenuSubButton
                                                                        asChild
                                                                        isActive={isChildActive}
                                                                        className="!h-9 rounded-md px-2 data-[active=true]:bg-transparent data-[active=true]:text-primary data-[active=true]:hover:bg-transparent"
                                                                    >
                                                                        <Link to={child.path}>
                                                                            <span
                                                                                className={cn(
                                                                                    'h-2.5 w-2.5 shrink-0 rounded-full border',
                                                                                    isChildActive
                                                                                        ? 'border-primary bg-primary/20'
                                                                                        : 'border-sidebar-foreground/45 bg-transparent',
                                                                                )}
                                                                            />
                                                                            <span className="truncate">{childLabel}</span>
                                                                        </Link>
                                                                    </SidebarMenuSubButton>
                                                                </SidebarMenuSubItem>
                                                            );
                                                        })}
                                                    </SidebarMenuSub>

                                                    {isCollapsed && collapsedMenuPath === item.path && (
                                                        <div className="absolute left-full top-0 ml-2 w-56 rounded-xl border bg-popover shadow-xl z-50 overflow-hidden">
                                                            <div className="px-3 py-2 text-xs font-bold text-muted-foreground border-b bg-muted/20 uppercase tracking-tight">
                                                                {itemLabel}
                                                            </div>
                                                            <div className="p-2">
                                                                {item.children.map((child) => {
                                                                    const isChildActive = location.pathname === child.path;
                                                                    const childLabel = getRouteLabel(child);
                                                                    return (
                                                                        <Link
                                                                            key={child.path}
                                                                            to={child.path}
                                                                            onClick={() => setCollapsedMenuPath(null)}
                                                                            className={cn(
                                                                                'flex items-center gap-2 rounded-md px-3 py-2 text-sm transition-colors',
                                                                                isChildActive ? 'text-primary' : 'hover:bg-accent/50',
                                                                            )}
                                                                        >
                                                                            <span
                                                                                className={cn(
                                                                                    'h-2.5 w-2.5 shrink-0 rounded-full border',
                                                                                    isChildActive
                                                                                        ? 'border-primary bg-primary/20'
                                                                                        : 'border-muted-foreground/40 bg-transparent',
                                                                                )}
                                                                            />
                                                                            <span className="flex-1">{childLabel}</span>
                                                                            {isChildActive && <Check className="h-3 w-3 text-primary" />}
                                                                        </Link>
                                                                    );
                                                                })}
                                                            </div>
                                                        </div>
                                                    )}
                                                </SidebarMenuItem>
                                            );
                                        }

                                        const isActive = location.pathname === item.path ||
                                            (item.path !== '/' && location.pathname.startsWith(`${item.path}/`));

                                        return (
                                            <SidebarMenuItem key={item.path}>
                                                <SidebarMenuButton
                                                    asChild
                                                    isActive={isActive}
                                                    tooltip={itemLabel}
                                                    className="relative h-9 rounded-lg px-2.5 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0 data-[active=true]:bg-primary/10 data-[active=true]:text-primary data-[active=true]:font-medium data-[active=true]:before:absolute data-[active=true]:before:left-0 data-[active=true]:before:top-2 data-[active=true]:before:bottom-2 data-[active=true]:before:w-[3px] data-[active=true]:before:rounded-full data-[active=true]:before:bg-primary"
                                                >
                                                    <Link to={item.path} onClick={() => { setCollapsedMenuPath(null); setOpenMobile(false); }}>
                                                        <Icon className={cn('h-[17px] w-[17px] shrink-0', isActive && 'text-primary')} />
                                                        <span className="truncate">{itemLabel}</span>
                                                    </Link>
                                                </SidebarMenuButton>
                                            </SidebarMenuItem>
                                        );
                                    })}
                                </SidebarMenu>
                            </div>
                        );
                    })}
                </SidebarContent>

                <SidebarFooter className="border-t px-2.5 py-2 group-data-[collapsible=icon]:px-2">
                    <ThemePicker isCollapsed={isCollapsed} />
                    <UserMenu isCollapsed={isCollapsed} />
                </SidebarFooter>
            </SidebarRoot>

            <CommandPalette isOpen={isSearchOpen} onClose={closeSearch} />
        </>
    );
}
