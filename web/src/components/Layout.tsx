import React, { Suspense } from 'react';
import { Outlet, useLocation, Link } from 'react-router-dom';
import { ChevronRight, Globe } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import Sidebar from './Sidebar';
import Loading from './Loading';
import { navRoutes, findRouteWithParents } from '../lib/routes';
import { Select, SelectContent, SelectItem, SelectTrigger } from './ui/select';
import { SidebarInset, SidebarProvider, SidebarTrigger } from './ui/sidebar';
import { AiAssistantRoot } from './ai/AiAssistantRoot';
import { ThemePicker } from './ThemePicker';

export default function Layout() {
  const location = useLocation();
  const { t, i18n } = useTranslation();
  const languageValue = i18n.resolvedLanguage === 'zh-CN' ? 'zh-CN' : 'en';
  const isZh = languageValue === 'zh-CN';

  const match = findRouteWithParents(navRoutes, location.pathname);
  const breadcrumbs = match
    ? [
        ...match.ancestors.map((a) => ({ label: a.label, labelKey: a.labelKey, path: a.path, isLink: !!a.component && a.path !== location.pathname })),
        { label: match.route.label, labelKey: match.route.labelKey, path: match.route.path, isLink: false },
      ]
    : [{ label: 'Overview', labelKey: 'rbac.overview', path: '/', isLink: false }];

  return (
    <SidebarProvider className="h-svh overflow-hidden" style={{ '--sidebar-width': '13.5rem', '--sidebar-width-icon': '64px' } as React.CSSProperties}>
      <a href="#aero-main-content" className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[100] focus:rounded-md focus:bg-primary focus:px-3 focus:py-1.5 focus:text-xs focus:font-medium focus:text-primary-foreground focus:shadow-md">
        {isZh ? '跳转到主内容' : 'Skip to main content'}
      </a>
      <Sidebar />
      <SidebarInset className="min-h-0 min-w-0 overflow-hidden">
        <header className="z-10 flex h-14 shrink-0 items-center gap-4 border-b border-border/90 bg-[hsl(var(--ui-topbar)/0.92)] px-4 shadow-[0_1px_2px_rgb(15_23_42/0.03)] backdrop-blur-md">
          <SidebarTrigger className="h-8 w-8 text-muted-foreground hover:text-foreground" />
          <div className="mx-1 h-4 w-[1px] bg-border" />
          <nav aria-label={isZh ? '面包屑导航' : 'Breadcrumb'} className="flex items-center overflow-hidden text-sm font-medium">
            {breadcrumbs.map((crumb, i) => (
              <React.Fragment key={crumb.path + i}>
                {i > 0 && <ChevronRight className="mx-2 h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                {crumb.isLink ? (
                  <Link to={crumb.path} className="truncate text-muted-foreground transition-colors hover:text-foreground">
                    {t(crumb.labelKey, { defaultValue: crumb.label })}
                  </Link>
                ) : (
                  <span aria-current={i === breadcrumbs.length - 1 ? 'page' : undefined} className={i === breadcrumbs.length - 1 ? 'truncate text-foreground' : 'cursor-default truncate text-muted-foreground'}>
                    {t(crumb.labelKey, { defaultValue: crumb.label })}
                  </span>
                )}
              </React.Fragment>
            ))}
          </nav>

          <div className="ml-auto flex items-center gap-1">
            <a
              href="https://github.com/zerolincku/aero-kube" target="_blank" rel="noreferrer"
              className="inline-flex h-8 w-10 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent/50 hover:text-foreground"
              aria-label="Open GitHub repository" title="GitHub"
            >
              <svg viewBox="0 0 24 24" className="h-5 w-5" fill="currentColor" aria-hidden="true">
                <path d="M12 .5C5.649.5.5 5.649.5 12c0 5.084 3.292 9.387 7.862 10.91.575.106.786-.25.786-.556 0-.274-.01-1-.016-1.962-3.197.694-3.872-1.54-3.872-1.54-.523-1.329-1.278-1.682-1.278-1.682-1.044-.714.079-.699.079-.699 1.155.081 1.762 1.186 1.762 1.186 1.026 1.759 2.692 1.251 3.348.957.104-.743.402-1.251.731-1.539-2.553-.291-5.238-1.276-5.238-5.679 0-1.255.449-2.281 1.184-3.085-.118-.291-.513-1.462.112-3.049 0 0 .965-.309 3.162 1.179a10.997 10.997 0 0 1 2.878-.387c.976.004 1.96.132 2.879.387 2.195-1.488 3.159-1.179 3.159-1.179.627 1.587.232 2.758.114 3.049.737.804 1.183 1.83 1.183 3.085 0 4.414-2.689 5.384-5.25 5.669.413.355.781 1.059.781 2.135 0 1.541-.014 2.783-.014 3.162 0 .309.207.668.793.554C20.211 21.383 23.5 17.082 23.5 12c0-6.351-5.149-11.5-11.5-11.5z" />
              </svg>
            </a>
            <ThemePicker variant="header" />
            <div className="w-10">
              <Select value={languageValue} onValueChange={(v) => { void i18n.changeLanguage(v as 'en' | 'zh-CN'); }}>
                <SelectTrigger className="h-8 w-10 justify-center border-0 bg-transparent px-0 shadow-none ring-0 hover:bg-accent/50 focus:ring-0 focus:ring-offset-0 [&>svg:last-child]:hidden" aria-label={t('settings.preferences.language')} title={t('settings.preferences.language')}>
                  <Globe className="h-5 w-5 text-muted-foreground" />
                </SelectTrigger>
                <SelectContent side="bottom" align="end" className="w-32 min-w-32">
                  <SelectItem value="en">{t('common.language.english')}</SelectItem>
                  <SelectItem value="zh-CN">{t('common.language.chineseSimplified')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </header>
        <main
          id="aero-main-content"
          tabIndex={-1}
          style={{ backgroundImage: 'var(--ui-canvas-glow)' }}
          className="aero-scroll flex min-h-0 min-w-0 flex-1 flex-col overflow-x-hidden overflow-y-auto [scrollbar-gutter:stable] bg-[hsl(var(--ui-canvas))] p-[var(--ui-page-padding-mobile)] outline-none sm:p-[var(--ui-page-padding)]"
        >
          <div className="flex w-full min-w-0 flex-1 flex-col">
            <Suspense key={location.pathname} fallback={<Loading scope="content" />}><Outlet /></Suspense>
          </div>
        </main>
      </SidebarInset>
      <AiAssistantRoot />
    </SidebarProvider>
  );
}
