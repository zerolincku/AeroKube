import { Suspense } from 'react';
import { Outlet, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import Loading from './Loading';
import { TopNav } from './TopNav';
import { TopNavScopeContext } from './clusters/TopNavScopeContext';
import { AiAssistantRoot } from './ai/AiAssistantRoot';

export default function Layout() {
  const location = useLocation();
  const { i18n } = useTranslation();
  const isZh = i18n.resolvedLanguage === 'zh-CN';

  return (
    <TopNavScopeContext.Provider value={true}>
      <div className="flex min-h-svh flex-col bg-[hsl(var(--ui-canvas))] text-foreground">
        <a
          href="#aero-main-content"
          className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[100] focus:rounded-md focus:bg-primary focus:px-3 focus:py-1.5 focus:text-xs focus:font-medium focus:text-primary-foreground focus:shadow-md"
        >
          {isZh ? '跳转到主内容' : 'Skip to main content'}
        </a>
        <TopNav />
        <main
          id="aero-main-content"
          tabIndex={-1}
          className="relative flex min-h-0 min-w-0 flex-1 flex-col outline-none"
        >
          <div
            aria-hidden="true"
            className="ak-hero-grid pointer-events-none absolute inset-x-0 top-0 h-[360px]"
          />
          <div className="relative mx-auto flex w-full min-w-0 flex-1 flex-col px-4 py-[var(--ui-page-padding-mobile)] sm:px-5 sm:py-[var(--ui-page-padding)]">
            <Suspense key={location.pathname} fallback={<Loading scope="content" />}>
              <Outlet />
            </Suspense>
          </div>
        </main>
        <AiAssistantRoot />
      </div>
    </TopNavScopeContext.Provider>
  );
}
