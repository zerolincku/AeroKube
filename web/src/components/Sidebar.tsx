import { useState, useEffect, useMemo } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ChevronRight, Check, Search, Box } from 'lucide-react';
import { useStore } from '@/store/useStore';
import { cn } from '../lib/utils';
import { visibleRoutes, type RouteConfig } from '../lib/routes';
import { BrandMark } from './BrandMark';
import {
  Sidebar as SidebarRoot, SidebarContent, SidebarFooter, SidebarHeader, SidebarMenu,
  SidebarMenuButton, SidebarMenuItem, SidebarMenuSub, SidebarMenuSubButton, SidebarMenuSubItem, useSidebar,
} from './ui/sidebar';
import { UserMenu } from './UserMenu';
import { CommandPalette } from './CommandPalette';
import { useKeyboardShortcut } from '../hooks/use-keyboard-shortcut';

const SIDEBAR_GROUPS = ['workspace', 'infra', 'workloads', 'network', 'config', 'storage', 'extensions', 'clusterGovernance', 'governance', 'system'] as const;
const ACTIVE_BTN_CLS = 'relative h-9 rounded-lg px-2.5 text-sidebar-foreground/85 hover:bg-sidebar-accent/70 hover:text-sidebar-accent-foreground group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:px-0 data-[active=true]:bg-card data-[active=true]:text-primary data-[active=true]:font-semibold data-[active=true]:shadow-[var(--ui-shadow-nav-active)] data-[active=true]:ring-1 data-[active=true]:ring-border/80 dark:data-[active=true]:bg-primary/15 dark:data-[active=true]:ring-primary/25 data-[active=true]:before:absolute data-[active=true]:before:left-0 data-[active=true]:before:top-2 data-[active=true]:before:bottom-2 data-[active=true]:before:w-[3px] data-[active=true]:before:rounded-full data-[active=true]:before:bg-primary';

export default function Sidebar() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const navRoutes = useMemo(() => visibleRoutes(identity), [identity]);
  const location = useLocation();
  const { state, setOpenMobile } = useSidebar();
  const isCollapsed = state === 'collapsed';

  const matchingParentPaths = navRoutes
    .filter((item) => item.children && (location.pathname === item.path || item.children.some((c) => location.pathname === c.path)))
    .map((item) => item.path);

  const [menuState, setMenuState] = useState<{ pathname: string; expanded: string[] }>(() => ({
    pathname: location.pathname,
    expanded: matchingParentPaths,
  }));
  const [collapsedMenuPath, setCollapsedMenuPath] = useState<string | null>(null);
  const [isSearchOpen, setIsSearchOpen] = useState(false);

  const expandedMenus = menuState.pathname === location.pathname
    ? menuState.expanded
    : Array.from(new Set([...menuState.expanded, ...matchingParentPaths]));

  const getRouteLabel = (route: RouteConfig) => t(route.labelKey, { defaultValue: route.label });

  const toggleMenu = (key: string) => {
    if (isCollapsed) return setCollapsedMenuPath((p) => (p === key ? null : key));
    setCollapsedMenuPath(null);
    setMenuState((prev) => {
      const base = prev.pathname === location.pathname ? prev.expanded : Array.from(new Set([...prev.expanded, ...matchingParentPaths]));
      return { pathname: location.pathname, expanded: base.includes(key) ? base.filter((x) => x !== key) : [...base, key] };
    });
  };

  useKeyboardShortcut('k', () => setIsSearchOpen(true), { ctrlOrMetaKey: true, preventDefault: true });

  useEffect(() => {
    if (!collapsedMenuPath) return;
    const handleClick = (e: MouseEvent) => {
      if (!(e.target as HTMLElement | null)?.closest('[data-collapsed-menu-root="true"]')) setCollapsedMenuPath(null);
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
              <SidebarMenuButton size="lg" className="h-11 gap-2.5 px-2 text-sidebar-foreground hover:bg-transparent active:bg-transparent group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
                <BrandMark size="md" className="group-data-[collapsible=icon]:h-7 group-data-[collapsible=icon]:w-7" />
                <div className="flex flex-col leading-none group-data-[collapsible=icon]:hidden">
                  <span className="whitespace-nowrap text-[16px] font-bold tracking-tight">{t('app.brand')}</span>
                  <span className="mt-1 whitespace-nowrap text-[10px] font-medium text-sidebar-foreground/55">{t('app.platformTag')}</span>
                </div>
              </SidebarMenuButton>
            </SidebarMenuItem>
            <SidebarMenuItem className="mt-2.5 group-data-[collapsible=icon]:mt-2">
              <SidebarMenuButton
                onClick={() => setIsSearchOpen(true)}
                tooltip={t('sidebar.quickSearch')}
                className="h-9 gap-2 rounded-lg border border-sidebar-border/90 bg-card px-2.5 text-xs text-sidebar-foreground/75 shadow-[0_1px_2px_rgb(15_23_42/0.04)] hover:border-border hover:bg-card hover:text-sidebar-foreground dark:bg-sidebar-accent/40 dark:shadow-none dark:hover:bg-sidebar-accent/70 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:px-0 group-data-[collapsible=icon]:shadow-none"
              >
                <Search className="h-4 w-4 shrink-0 text-sidebar-foreground/65" />
                <span className="truncate whitespace-nowrap font-medium group-data-[collapsible=icon]:hidden">{t('sidebar.quickSearchPlaceholder')}</span>
                <span className="ml-auto rounded border border-sidebar-border bg-muted/75 px-1.5 py-0.5 font-mono text-[10px] text-sidebar-foreground/65 group-data-[collapsible=icon]:hidden">⌘K</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>

        <SidebarContent className="aero-scroll px-2.5 pb-2 group-data-[collapsible=icon]:px-2">
          {SIDEBAR_GROUPS.map((groupKey) => {
            const groupRoutes = navRoutes.filter((r) => !r.hideInSidebar && (r.group ?? 'governance') === groupKey);
            if (!groupRoutes.length) return null;
            return (
              <div key={groupKey} className="mb-1">
                <div className="px-2.5 pt-3 pb-1 text-[11px] font-semibold tracking-wider text-sidebar-foreground/50 uppercase group-data-[collapsible=icon]:hidden">
                  {t(`sidebar.groups.${groupKey}` as const)}
                </div>
                <SidebarMenu>
                  {groupRoutes.map((item) => {
                    const Icon = item.icon || Box;
                    const itemLabel = getRouteLabel(item);
                    if (item.children) {
                      const isExpanded = expandedMenus.includes(item.path) && !isCollapsed;
                      const isActiveParent = location.pathname === item.path || item.children.some((c) => location.pathname === c.path);
                      return (
                        <SidebarMenuItem key={item.path} data-collapsed-menu-root="true">
                          <SidebarMenuButton onClick={() => toggleMenu(item.path)} isActive={isActiveParent} tooltip={itemLabel} className={ACTIVE_BTN_CLS}>
                            <Icon className={cn('h-[17px] w-[17px] shrink-0', isActiveParent && 'text-primary')} />
                            <span className="truncate">{itemLabel}</span>
                            <ChevronRight className={cn('ml-auto h-4 w-4 transition-transform group-data-[collapsible=icon]:hidden', isExpanded && 'rotate-90', isActiveParent && 'text-primary')} />
                          </SidebarMenuButton>
                          <SidebarMenuSub className={cn('mx-4 my-1 border-l border-sidebar-border/80 px-2.5 py-1', !isExpanded && 'hidden')}>
                            {item.children.map((child) => {
                              const isChildActive = location.pathname === child.path;
                              return (
                                <SidebarMenuSubItem key={child.path}>
                                  <SidebarMenuSubButton asChild isActive={isChildActive} className="!h-9 rounded-md px-2 data-[active=true]:bg-transparent data-[active=true]:text-primary data-[active=true]:hover:bg-transparent">
                                    <Link to={child.path}>
                                      <span className={cn('h-2.5 w-2.5 shrink-0 rounded-full border', isChildActive ? 'border-primary bg-primary/20' : 'border-sidebar-foreground/45 bg-transparent')} />
                                      <span className="truncate">{getRouteLabel(child)}</span>
                                    </Link>
                                  </SidebarMenuSubButton>
                                </SidebarMenuSubItem>
                              );
                            })}
                          </SidebarMenuSub>
                          {isCollapsed && collapsedMenuPath === item.path && (
                            <div className="absolute left-full top-0 z-50 ml-2 w-56 overflow-hidden rounded-xl border bg-popover shadow-xl">
                              <div className="border-b bg-muted/20 px-3 py-2 text-xs font-bold tracking-tight text-muted-foreground uppercase">{itemLabel}</div>
                              <div className="p-2">
                                {item.children.map((child) => {
                                  const isChildActive = location.pathname === child.path;
                                  return (
                                    <Link key={child.path} to={child.path} onClick={() => setCollapsedMenuPath(null)} className={cn('flex items-center gap-2 rounded-md px-3 py-2 text-sm transition-colors', isChildActive ? 'text-primary' : 'hover:bg-accent/50')}>
                                      <span className={cn('h-2.5 w-2.5 shrink-0 rounded-full border', isChildActive ? 'border-primary bg-primary/20' : 'border-muted-foreground/40 bg-transparent')} />
                                      <span className="flex-1">{getRouteLabel(child)}</span>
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

                    const isActive = location.pathname === item.path || (item.path !== '/' && location.pathname.startsWith(`${item.path}/`));
                    return (
                      <SidebarMenuItem key={item.path}>
                        <SidebarMenuButton asChild isActive={isActive} tooltip={itemLabel} className={cn(ACTIVE_BTN_CLS, 'group-data-[collapsible=icon]:justify-center')}>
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

        <SidebarFooter className="border-t border-sidebar-border/90 px-2.5 py-2 group-data-[collapsible=icon]:px-2">
          <UserMenu isCollapsed={isCollapsed} />
        </SidebarFooter>
      </SidebarRoot>
      <CommandPalette isOpen={isSearchOpen} onClose={() => setIsSearchOpen(false)} />
    </>
  );
}
