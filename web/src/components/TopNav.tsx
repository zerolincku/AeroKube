import { useEffect, useMemo, useState } from 'react';
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Box, Check, ChevronDown, Globe, Menu, Moon, Search, Sparkles, Sun,
} from 'lucide-react';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { can } from '@/api/modules/rbac';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { useStore } from '@/store/useStore';
import { visibleRoutes, type RouteConfig, type RouteGroup } from '@/lib/routes';
import { cn } from '@/lib/utils';
import { useKeyboardShortcut } from '@/hooks/use-keyboard-shortcut';
import { BrandMark } from './BrandMark';
import { CommandPalette } from './CommandPalette';
import { ThemePicker } from './ThemePicker';
import { UserMenu } from './UserMenu';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger } from './ui/select';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from './ui/sheet';

interface TopNavTabSpec {
  id: string;
  labelKey: string;
  groups?: RouteGroup[];
  paths?: string[];
  excludePaths?: string[];
}

const TOP_NAV_TABS: TopNavTabSpec[] = [
  { id: 'overview', labelKey: 'topNav.tabs.overview', groups: ['workspace'] },
  { id: 'infra', labelKey: 'topNav.tabs.infra', groups: ['infra'] },
  { id: 'workloads', labelKey: 'topNav.tabs.workloads', groups: ['workloads'], excludePaths: ['/pods'] },
  { id: 'pods', labelKey: 'topNav.tabs.pods', paths: ['/pods'] },
  { id: 'network', labelKey: 'topNav.tabs.network', groups: ['network'] },
  { id: 'storage', labelKey: 'topNav.tabs.storage', groups: ['storage', 'config'] },
  { id: 'governance', labelKey: 'topNav.tabs.governance', groups: ['extensions', 'clusterGovernance', 'governance', 'system'] },
];

function isRouteActive(pathname: string, route: RouteConfig): boolean {
  if (route.path === '/') return pathname === '/';
  return pathname === route.path || pathname.startsWith(`${route.path}/`);
}

function getClusterDotColor(status?: string): string {
  const s = (status ?? '').toLowerCase();
  if (s === 'ready' || s === 'healthy' || s === 'online') return 'bg-status-success';
  if (s === 'error' || s === 'unhealthy' || s === 'offline') return 'bg-status-danger';
  return 'bg-status-warning';
}

const CLUSTER_ONLY_PREFIXES = [
  '/clusters',
  '/nodes',
  '/namespaces',
  '/rbac',
  '/settings',
  '/account',
  '/pvs',
  '/storageclasses',
  '/csidrivers',
  '/ingressclasses',
];

function isNamespaceScopedPath(pathname: string): boolean {
  if (pathname === '/') return false;
  return !CLUSTER_ONLY_PREFIXES.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));
}

export function TopNav() {
  const { t, i18n } = useTranslation();
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();

  const identity = useStore((s) => s.identity);
  const theme = useStore((s) => s.theme);
  const setTheme = useStore((s) => s.setTheme);
  const activeClusterId = useStore((s) => s.activeClusterId);
  const activeNamespace = useStore((s) => s.activeNamespace);
  const setActiveClusterContext = useStore((s) => s.setActiveClusterContext);
  const setAiViewMode = useStore((s) => s.setAiViewMode);

  const canReadClusters = can(identity, 'clusters.read');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canUseAI = can(identity, 'ai.use');

  const [isSearchOpen, setIsSearchOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [namespaces, setNamespaces] = useState<ClusterNamespace[]>([]);

  useKeyboardShortcut('k', () => setIsSearchOpen(true), { ctrlOrMetaKey: true, preventDefault: true });

  useEffect(() => {
    if (!canReadClusters) return;
    let active = true;
    clustersApi
      .list({ page: 1, page_size: 50 })
      .then((res) => {
        if (!active) return;
        const enabled = (res.items ?? []).filter((c) => c.enabled);
        setClusters(enabled);
        if (enabled.length > 0) {
          const currentId = useStore.getState().activeClusterId;
          const urlCluster = new URLSearchParams(window.location.hash.split('?')[1] || '').get('cluster') || '';
          const preferred = enabled.find((c) => c.status === 'ready') ?? enabled[0];
          if (!urlCluster && (!currentId || !enabled.some((c) => c.id === currentId))) {
            useStore.getState().setActiveClusterContext(preferred.id, ALL_NAMESPACES);
          }
        }
      })
      .catch(() => {
        if (active) setClusters([]);
      });
    return () => {
      active = false;
    };
  }, [canReadClusters]);

  const effectiveClusterId = searchParams.get('cluster') || activeClusterId;
  const activeCluster = clusters.find((c) => c.id === effectiveClusterId) ?? clusters.find((c) => c.status === 'ready') ?? clusters[0] ?? null;
  const showNamespaceSelector = canReadClusters && canReadNamespaces && Boolean(activeCluster) && isNamespaceScopedPath(location.pathname);
  const effectiveNamespace = searchParams.get('namespace') || activeNamespace || ALL_NAMESPACES;

  useEffect(() => {
    if (!showNamespaceSelector || !activeCluster?.id) return;
    let active = true;
    namespacesApi
      .list(activeCluster.id, { page: 1, page_size: 200 })
      .then((res) => {
        if (!active) return;
        setNamespaces(res.items ?? []);
      })
      .catch(() => {
        if (active) setNamespaces([]);
      });
    return () => {
      active = false;
    };
  }, [showNamespaceSelector, activeCluster?.id]);

  const handleSelectCluster = (clusterId: string) => {
    setActiveClusterContext(clusterId, ALL_NAMESPACES);
    if (searchParams.has('cluster') || searchParams.has('namespace')) {
      const next = new URLSearchParams(searchParams);
      next.set('cluster', clusterId);
      if (next.has('namespace')) next.set('namespace', ALL_NAMESPACES);
      setSearchParams(next, { replace: true });
    }
  };

  const handleSelectNamespace = (ns: string) => {
    if (!activeCluster) return;
    setActiveClusterContext(activeCluster.id, ns);
    const next = new URLSearchParams(searchParams);
    next.set('cluster', activeCluster.id);
    next.set('namespace', ns);
    setSearchParams(next, { replace: true });
  };

  const routes = useMemo(
    () => visibleRoutes(identity).filter((r) => !r.hideInSidebar),
    [identity],
  );

  const navTabs = useMemo(() => {
    return TOP_NAV_TABS.map((spec) => {
      const matched = routes.filter((r) => {
        if (spec.paths) return spec.paths.includes(r.path);
        if (spec.excludePaths?.includes(r.path)) return false;
        return r.group ? Boolean(spec.groups?.includes(r.group)) : false;
      });
      return { spec, routes: matched };
    }).filter((entry) => entry.routes.length > 0);
  }, [routes]);

  const getRouteLabel = (route: RouteConfig) => t(route.labelKey, { defaultValue: route.label });

  const isTabActive = (entry: { spec: TopNavTabSpec; routes: RouteConfig[] }) => {
    if (entry.routes.some((r) => isRouteActive(location.pathname, r))) return true;
    // Handle hidden detail routes such as /clusters/:id or /rbac/roles/:id/members
    if (entry.spec.id === 'infra' && location.pathname.startsWith('/clusters/')) return true;
    if (entry.spec.id === 'governance' && location.pathname.startsWith('/rbac/')) return true;
    return false;
  };

  const languageValue = i18n.resolvedLanguage === 'zh-CN' ? 'zh-CN' : 'en';
  const resolvedDark =
    theme === 'dark'
    || (theme === 'system' && typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches);

  const toggleLightDark = () => {
    setTheme(resolvedDark ? 'light' : 'dark');
  };

  return (
    <>
      <header className="sticky top-0 z-30 shrink-0 bg-[hsl(var(--ui-topbar)/0.95)] backdrop-blur-md">
        {/* Row 1: Brand + Cluster Context + Utility Controls */}
        <div className="flex h-[52px] w-full items-center justify-between gap-2 border-b border-border/65 px-4 sm:gap-3 sm:px-5">
          <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden sm:gap-3">
            <button
              type="button"
              onClick={() => setMobileMenuOpen(true)}
              aria-label={t('topNav.openMenu')}
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border/80 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground lg:hidden"
            >
              <Menu className="h-4 w-4" />
            </button>

            <Link
              to="/"
              className="flex shrink-0 items-center gap-2 rounded-md text-foreground transition-opacity hover:opacity-85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <BrandMark size="sm" />
              <span className="whitespace-nowrap text-[15px] font-semibold tracking-tight">{t('app.brand')}</span>
            </Link>

            {canReadClusters && clusters.length > 0 && activeCluster && (
              <>
                <span className="hidden h-5 w-px shrink-0 bg-border sm:inline-block" aria-hidden="true" />
                <div className="inline-flex min-w-0 max-w-full items-center gap-1 overflow-hidden rounded-full border border-border/85 bg-card p-0.5">
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <button
                        type="button"
                        aria-label={t('topNav.switchCluster')}
                        className="inline-flex h-7 min-w-0 max-w-[160px] shrink items-center gap-1.5 rounded-full px-2.5 text-xs font-medium text-foreground transition-colors hover:bg-accent focus-visible:bg-accent focus-visible:outline-none md:max-w-[180px]"
                      >
                        <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', getClusterDotColor(activeCluster.status))} />
                        <span className="truncate font-mono">{activeCluster.code || activeCluster.name}</span>
                        <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start" className="w-64 rounded-xl p-1.5">
                      <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                        {t('topNav.switchCluster')}
                      </DropdownMenuLabel>
                      <DropdownMenuSeparator />
                      {clusters.map((cluster) => {
                        const selected = cluster.id === activeCluster.id;
                        return (
                          <DropdownMenuItem
                            key={cluster.id}
                            onSelect={() => handleSelectCluster(cluster.id)}
                            className="flex cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 text-xs"
                          >
                            <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', getClusterDotColor(cluster.status))} />
                            <div className="min-w-0 flex-1">
                              <div className="truncate font-medium text-foreground">{cluster.name}</div>
                              <div className="truncate font-mono text-[11px] text-muted-foreground">
                                {cluster.code}{cluster.kubernetes_version ? ` · ${cluster.kubernetes_version}` : ''}
                              </div>
                            </div>
                            {selected && <Check className="h-3.5 w-3.5 shrink-0 text-primary" />}
                          </DropdownMenuItem>
                        );
                      })}
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        onSelect={() => navigate('/clusters')}
                        className="cursor-pointer rounded-lg px-2.5 py-1.5 text-xs text-muted-foreground"
                      >
                        {t('clusters.nav')} →
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>

                  {showNamespaceSelector && (
                    <>
                      <span className="hidden shrink-0 select-none text-xs text-muted-foreground/50 sm:inline" aria-hidden="true">/</span>
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <button
                            type="button"
                            aria-label={t('workloads.selectNamespace')}
                            className="hidden h-7 min-w-0 max-w-[140px] shrink items-center gap-1 rounded-full px-2.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:bg-accent focus-visible:outline-none sm:inline-flex md:max-w-[180px]"
                          >
                            <span className={cn('truncate', effectiveNamespace !== ALL_NAMESPACES && 'font-mono text-foreground')}>
                              {effectiveNamespace === ALL_NAMESPACES ? t('workloads.allNamespaces') : effectiveNamespace}
                            </span>
                            <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                          </button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="start" className="max-h-80 w-60 overflow-y-auto rounded-xl p-1.5">
                          <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                            {t('workloads.selectNamespace')}
                          </DropdownMenuLabel>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            onSelect={() => handleSelectNamespace(ALL_NAMESPACES)}
                            className="flex cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs"
                          >
                            <span className="font-medium text-foreground">{t('workloads.allNamespaces')}</span>
                            {effectiveNamespace === ALL_NAMESPACES && <Check className="h-3.5 w-3.5 shrink-0 text-primary" />}
                          </DropdownMenuItem>
                          {namespaces.length > 0 && <DropdownMenuSeparator />}
                          {namespaces.map((ns) => {
                            const selected = ns.name === effectiveNamespace;
                            return (
                              <DropdownMenuItem
                                key={ns.name}
                                onSelect={() => handleSelectNamespace(ns.name)}
                                className="flex cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs"
                              >
                                <div className="min-w-0 flex-1">
                                  <div className="truncate font-mono text-foreground">{ns.name}</div>
                                  {ns.display_name && <div className="truncate text-[10px] text-muted-foreground">{ns.display_name}</div>}
                                </div>
                                {selected && <Check className="h-3.5 w-3.5 shrink-0 text-primary" />}
                              </DropdownMenuItem>
                            );
                          })}
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </>
                  )}
                </div>
              </>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
            <button
              type="button"
              onClick={() => setIsSearchOpen(true)}
              aria-label={t('sidebar.quickSearch')}
              className="inline-flex h-8 shrink-0 items-center gap-2 rounded-lg border border-border/85 bg-muted/40 px-2.5 text-xs text-muted-foreground transition-colors hover:bg-accent hover:text-foreground md:w-32 lg:w-44 xl:w-52"
            >
              <Search className="h-3.5 w-3.5 shrink-0" />
              <span className="hidden flex-1 truncate text-left md:inline">{t('topNav.search')}</span>
              <kbd className="hidden rounded border border-border/80 bg-card px-1.5 py-0.5 font-mono text-[10px] leading-none text-muted-foreground lg:inline">⌘K</kbd>
            </button>

            {canUseAI && (
              <button
                type="button"
                onClick={() => setAiViewMode('drawer')}
                className="hidden h-8 items-center gap-1.5 rounded-lg border border-violet-500/25 bg-violet-500/[0.08] px-2.5 text-xs font-medium text-violet-700 transition-colors hover:bg-violet-500/[0.14] dark:border-violet-400/25 dark:bg-violet-400/10 dark:text-violet-300 dark:hover:bg-violet-400/15 md:inline-flex"
              >
                <Sparkles className="h-3.5 w-3.5" />
                <span>{t('topNav.aiOps')}</span>
              </button>
            )}

            <button
              type="button"
              onClick={toggleLightDark}
              aria-label={t('topNav.toggleTheme')}
              title={t('topNav.toggleTheme')}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-transparent text-muted-foreground transition-colors hover:border-border/70 hover:bg-accent hover:text-foreground"
            >
              {resolvedDark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>

            <ThemePicker variant="header" />

            <div className="w-8">
              <Select value={languageValue} onValueChange={(v) => { void i18n.changeLanguage(v as 'en' | 'zh-CN'); }}>
                <SelectTrigger
                  className="h-8 w-8 justify-center border-0 bg-transparent px-0 shadow-none ring-0 hover:bg-accent focus:ring-0 focus:ring-offset-0 [&>svg:last-child]:hidden"
                  aria-label={t('settings.preferences.language')}
                  title={t('settings.preferences.language')}
                >
                  <Globe className="h-4 w-4 text-muted-foreground" />
                </SelectTrigger>
                <SelectContent side="bottom" align="end" className="w-32 min-w-32">
                  <SelectItem value="en">{t('common.language.english')}</SelectItem>
                  <SelectItem value="zh-CN">{t('common.language.chineseSimplified')}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <UserMenu variant="header" />
          </div>
        </div>

        {/* Row 2: Two-Tier Horizontal Underline Navigation */}
        <nav
          aria-label="Primary"
          className="hidden h-10 w-full border-b border-border lg:block"
        >
          <div className="flex h-full w-full items-center gap-1 overflow-x-auto px-4 sm:px-5 [scrollbar-width:none]">
            {navTabs.map((entry) => {
              const active = isTabActive(entry);
              const baseCls = cn(
                'relative inline-flex h-full shrink-0 items-center gap-1 whitespace-nowrap px-3 text-[13px] transition-colors outline-none focus:outline-none focus-visible:outline-none focus-visible:text-primary',
                active
                  ? 'font-semibold text-primary after:absolute after:inset-x-2.5 after:bottom-0 after:h-[2px] after:rounded-full after:bg-primary'
                  : 'font-normal text-muted-foreground hover:text-primary focus-visible:after:absolute focus-visible:after:inset-x-2.5 focus-visible:after:bottom-0 focus-visible:after:h-[2px] focus-visible:after:rounded-full focus-visible:after:bg-primary/35',
              );

              // Single visible route -> render directly as a clean link (also keeps single-permission RBAC tests crisp)
              if (entry.routes.length === 1) {
                const only = entry.routes[0];
                const label = entry.spec.paths?.includes(only.path)
                  ? t(entry.spec.labelKey)
                  : getRouteLabel(only);
                return (
                  <Link key={entry.spec.id} to={only.path} className={baseCls}>
                    <span>{label}</span>
                  </Link>
                );
              }

              // Group routes by RouteGroup when dropdown spans multiple groups
              const multiGroup = (entry.spec.groups?.length ?? 0) > 1;
              const subGroups = multiGroup
                ? (entry.spec.groups ?? [])
                    .map((g) => ({ key: g, items: entry.routes.filter((r) => r.group === g) }))
                    .filter((g) => g.items.length > 0)
                : [{ key: entry.spec.id, items: entry.routes }];

              return (
                <DropdownMenu key={entry.spec.id}>
                  <DropdownMenuTrigger asChild>
                    <button type="button" className={baseCls}>
                      <span>{t(entry.spec.labelKey)}</span>
                      <ChevronDown className={cn('h-3.5 w-3.5 opacity-60 transition-transform', active && 'opacity-80')} />
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" sideOffset={0} className="min-w-[216px] rounded-xl p-1.5 shadow-[var(--ui-shadow-overlay)]">
                    {subGroups.map((sg, sgIdx) => (
                      <div key={sg.key}>
                        {sgIdx > 0 && <DropdownMenuSeparator className="my-1" />}
                        {multiGroup && (
                          <DropdownMenuLabel className="px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                            {t(`sidebar.groups.${sg.key}` as const)}
                          </DropdownMenuLabel>
                        )}
                        {sg.items.map((route) => {
                          const Icon = route.icon || Box;
                          const itemActive = isRouteActive(location.pathname, route);
                          return (
                            <DropdownMenuItem
                              key={route.path}
                              asChild
                              className={cn(
                                'flex cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 text-xs',
                                itemActive && 'bg-primary/10 font-medium text-primary',
                              )}
                            >
                              <Link to={route.path}>
                                <Icon className={cn('h-3.5 w-3.5 shrink-0 text-muted-foreground', itemActive && 'text-primary')} />
                                <span className="flex-1 truncate">{getRouteLabel(route)}</span>
                                {itemActive && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-primary" />}
                              </Link>
                            </DropdownMenuItem>
                          );
                        })}
                      </div>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              );
            })}
          </div>
        </nav>
      </header>

      {/* Mobile Drawer */}
      <Sheet open={mobileMenuOpen} onOpenChange={setMobileMenuOpen}>
        <SheetContent side="left" className="flex w-72 flex-col p-0">
          <SheetHeader className="border-b px-4 py-3.5">
            <SheetTitle className="flex items-center gap-2 text-left text-base">
              <BrandMark size="sm" />
              <span>{t('app.brand')}</span>
            </SheetTitle>
          </SheetHeader>
          <div className="aero-scroll flex-1 overflow-y-auto px-3 py-3 space-y-4">
            {navTabs.map((entry) => (
              <div key={entry.spec.id} className="space-y-1">
                <div className="px-2.5 pb-0.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                  {t(entry.spec.labelKey)}
                </div>
                {entry.routes.map((route) => {
                  const Icon = route.icon || Box;
                  const itemActive = isRouteActive(location.pathname, route);
                  return (
                    <Link
                      key={route.path}
                      to={route.path}
                      onClick={() => setMobileMenuOpen(false)}
                      className={cn(
                        'flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm transition-colors',
                        itemActive
                          ? 'bg-primary/10 font-medium text-primary'
                          : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                      )}
                    >
                      <Icon className="h-4 w-4 shrink-0" />
                      <span className="truncate">{getRouteLabel(route)}</span>
                    </Link>
                  );
                })}
              </div>
            ))}
          </div>
        </SheetContent>
      </Sheet>

      <CommandPalette isOpen={isSearchOpen} onClose={() => setIsSearchOpen(false)} />
    </>
  );
}
