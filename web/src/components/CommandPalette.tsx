import React, { useRef, useState, useEffect, useMemo } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Search, ArrowUp, ArrowDown, CornerDownLeft, Box, type LucideIcon } from 'lucide-react';
import { useStore } from '@/store/useStore';
import { cn } from '../lib/utils';
import { visibleRoutes, type RouteConfig } from '../lib/routes';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from './ui/dialog';

function CommandPaletteDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const navRoutes = useMemo(() => visibleRoutes(identity), [identity]);
  const navigate = useNavigate();
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedIndex, setSelectedIndex] = useState(0);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const isComposingRef = useRef(false);
  const compositionEndAtRef = useRef(0);
  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const selectedItemRef = useRef<HTMLButtonElement>(null);

  const searchItems = useMemo(() => {
    const items: { key: string; displayLabel: string; breadcrumbs: string[]; keywords: string; icon: LucideIcon; path: string }[] = [];
    const flatten = (routes: RouteConfig[], parents: string[] = [], rootIcon?: LucideIcon) => {
      for (const route of routes) {
        const label = t(route.labelKey, { defaultValue: route.label });
        const crumbs = [...parents, label];
        const icon = rootIcon || route.icon || Box;
        if (route.component) {
          items.push({ key: route.path, displayLabel: label, breadcrumbs: crumbs, keywords: `${route.label} ${route.path}`.toLowerCase(), icon, path: route.path });
        }
        if (route.children) flatten(route.children, crumbs, icon);
      }
    };
    flatten(navRoutes);
    return items;
  }, [t, navRoutes]);

  const query = searchQuery.trim().toLowerCase();
  const filtered = searchItems.filter((it) =>
    !query ||
    it.displayLabel.toLowerCase().includes(query) ||
    it.breadcrumbs.some((c) => c.toLowerCase().includes(query)) ||
    it.keywords.includes(query),
  );
  const activeIdx = filtered.length > 0 ? Math.min(selectedIndex, filtered.length - 1) : 0;

  useEffect(() => {
    if (!selectedItemRef.current || !scrollContainerRef.current) return;
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    selectedItemRef.current.scrollIntoView?.({ block: 'nearest', behavior: reduced ? 'auto' : 'smooth' });
  }, [activeIdx]);

  return (
    <DialogContent
      showCloseButton={false}
      onOpenAutoFocus={(e) => { e.preventDefault(); searchInputRef.current?.focus(); }}
      className="top-[15vh] w-[calc(100%-2rem)] max-w-xl translate-y-0 gap-0 overflow-hidden rounded-xl border bg-popover p-0 shadow-2xl"
    >
      <DialogTitle className="sr-only">{t('sidebar.quickSearch')}</DialogTitle>
      <DialogDescription className="sr-only">{t('sidebar.searchPlaceholder')}</DialogDescription>
      <div className="flex items-center border-b px-4">
        <Search className="h-5 w-5 text-muted-foreground" />
        <input
          ref={searchInputRef}
          className="h-14 w-full bg-transparent px-3 text-base font-medium outline-none"
          placeholder={t('sidebar.searchPlaceholder')}
          aria-label={t('sidebar.searchPlaceholder')}
          value={searchQuery}
          onChange={(e) => { setSearchQuery(e.target.value); setSelectedIndex(0); }}
          onCompositionStart={() => { isComposingRef.current = true; }}
          onCompositionEnd={() => { isComposingRef.current = false; compositionEndAtRef.current = performance.now(); }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229 || isComposingRef.current || performance.now() - compositionEndAtRef.current < 50) return;
            if (e.key === 'ArrowDown') { e.preventDefault(); setSelectedIndex((p) => (p + 1) % (filtered.length || 1)); }
            if (e.key === 'ArrowUp') { e.preventDefault(); setSelectedIndex((p) => (p - 1 + (filtered.length || 1)) % (filtered.length || 1)); }
            if (e.key === 'Enter' && filtered[activeIdx]) { navigate(filtered[activeIdx].path); onClose(); }
          }}
        />
        <div className="flex items-center gap-1.5 rounded border bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{t('sidebar.esc')}</div>
      </div>

      <div className="max-h-[300px] overflow-y-auto overscroll-contain p-2" ref={scrollContainerRef}>
        {filtered.map((item, idx) => (
          <button
            type="button"
            key={item.key}
            ref={idx === activeIdx ? selectedItemRef : null}
            onClick={() => { navigate(item.path); onClose(); }}
            onMouseEnter={() => setSelectedIndex(idx)}
            className={cn('flex w-full cursor-pointer items-center justify-between rounded-lg px-3 py-3 text-left transition-colors', idx === activeIdx ? 'bg-accent text-accent-foreground' : 'hover:bg-accent/50')}
          >
            <div className="flex items-center gap-3">
              <item.icon className={cn('h-4 w-4', idx === activeIdx ? 'text-primary' : 'text-muted-foreground')} />
              <div className="flex items-center gap-1.5 text-sm font-medium">
                {item.breadcrumbs.map((crumb, ci) => (
                  <React.Fragment key={`${item.path}-${ci}`}>
                    {ci > 0 && <span className="opacity-30">›</span>}
                    <span className={ci === item.breadcrumbs.length - 1 ? '' : 'text-xs opacity-60'}>{crumb}</span>
                  </React.Fragment>
                ))}
              </div>
            </div>
            {idx === activeIdx && <CornerDownLeft className="h-3.5 w-3.5 opacity-40" />}
          </button>
        ))}
        {filtered.length === 0 && <div className="py-12 text-center text-sm text-muted-foreground">{t('sidebar.noResults', { query: searchQuery })}</div>}
      </div>

      <div className="flex items-center justify-between border-t bg-muted/30 px-4 py-3 text-[11px] font-medium text-muted-foreground">
        <div className="flex gap-4">
          <span className="flex items-center gap-1"><ArrowUp className="h-3 w-3" /><ArrowDown className="h-3 w-3" />{t('common.actions.navigate')}</span>
          <span className="flex items-center gap-1"><CornerDownLeft className="h-3 w-3" /> {t('common.actions.select')}</span>
        </div>
        <span>{t('app.commandCenter')}</span>
      </div>
    </DialogContent>
  );
}

export function CommandPalette({ isOpen, onClose }: { isOpen: boolean; onClose: () => void }) {
  return (
    <Dialog open={isOpen} onOpenChange={(open) => { if (!open) onClose(); }}>
      {isOpen && <CommandPaletteDialog onClose={onClose} />}
    </Dialog>
  );
}
