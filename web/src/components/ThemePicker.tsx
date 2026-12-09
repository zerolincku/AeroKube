import { useTranslation } from 'react-i18next';
import { Palette, Sun, Moon, Monitor, Check } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { cn } from '../lib/utils';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { useStore } from '../store/useStore';
import { THEME_COLORS, THEME_SWATCH_COLOR } from '@/theme/palette';
import { SidebarMenu, SidebarMenuItem, SidebarMenuButton } from './ui/sidebar';

const MODE_ITEMS = [
  ['light', Sun],
  ['dark', Moon],
  ['system', Monitor],
] as const;

export function ThemePicker({ isCollapsed = false, variant = 'sidebar' }: { isCollapsed?: boolean; variant?: 'sidebar' | 'header' }) {
  const { t } = useTranslation();
  const { theme, setTheme, themeColor, setThemeColor, density, setDensity } = useStore(
    useShallow((s) => ({
      theme: s.theme, setTheme: s.setTheme, themeColor: s.themeColor,
      setThemeColor: s.setThemeColor, density: s.density, setDensity: s.setDensity,
    })),
  );

  return (
    <Popover>
      {variant === 'header' ? (
        <PopoverTrigger asChild>
          <button type="button" className="inline-flex h-8 w-10 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent/50 hover:text-foreground" aria-label={t('sidebar.appearance')} title={t('sidebar.appearance')}>
            <Palette className="h-5 w-5" />
          </button>
        </PopoverTrigger>
      ) : (
        <SidebarMenu>
          <SidebarMenuItem>
            <PopoverTrigger asChild>
              <SidebarMenuButton tooltip={t('sidebar.appearance')} className="h-10 justify-start gap-3 rounded-lg px-2.5 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:px-0">
                <div className="flex h-7 w-7 shrink-0 items-center justify-center group-data-[collapsible=icon]:h-[18px] group-data-[collapsible=icon]:w-[18px]">
                  <Palette className="h-[18px] w-[18px] shrink-0" />
                </div>
                <span className="truncate group-data-[collapsible=icon]:hidden">{t('sidebar.appearance')}</span>
              </SidebarMenuButton>
            </PopoverTrigger>
          </SidebarMenuItem>
        </SidebarMenu>
      )}

      <PopoverContent side={variant === 'header' ? 'bottom' : isCollapsed ? 'right' : 'top'} align={variant === 'header' ? 'end' : isCollapsed ? 'end' : 'start'} sideOffset={8} className="w-64 rounded-xl p-4 shadow-xl">
        <div className="space-y-4">
          <div className="space-y-1.5">
            <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.themeMode')}</p>
            <div className="flex gap-1 rounded-lg bg-muted/40 p-1">
              {MODE_ITEMS.map(([mode, Icon]) => (
                <Button key={mode} variant={theme === mode ? 'secondary' : 'ghost'} size="icon" className="h-8 w-full" onClick={() => setTheme(mode)} title={t(`common.theme.${mode}`)} aria-label={t(`common.theme.${mode}`)} aria-pressed={theme === mode}>
                  <Icon className="h-4 w-4" />
                </Button>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.accentColor')}</p>
            <div className="grid grid-cols-5 gap-2">
              {THEME_COLORS.map((color) => (
                <button
                  key={color} type="button" onClick={() => setThemeColor(color)}
                  className={cn('flex h-6 w-6 cursor-pointer items-center justify-center rounded-full border shadow-sm transition-transform hover:scale-110 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring', themeColor === color && 'ring-2 ring-primary ring-offset-2 ring-offset-popover')}
                  style={{ backgroundColor: THEME_SWATCH_COLOR[color] }}
                  aria-label={`${t('sidebar.accentColor')} ${color}`} aria-pressed={themeColor === color} title={color}
                >
                  {themeColor === color && <Check className="h-3 w-3 text-white" />}
                </button>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.density')}</p>
            <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted/40 p-1">
              {(['default', 'compact'] as const).map((item) => (
                <Button key={item} variant={density === item ? 'secondary' : 'ghost'} size="sm" className="h-7 w-full text-xs" onClick={() => setDensity(item)} aria-pressed={density === item}>
                  {t(item === 'default' ? 'sidebar.densityDefault' : 'sidebar.densityCompact')}
                </Button>
              ))}
            </div>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
