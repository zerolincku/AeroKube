import { useTranslation } from 'react-i18next';
import { Palette, Sun, Moon, Monitor, Check } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { cn } from '../lib/utils';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { useStore } from '../store/useStore';
import { THEME_COLORS, THEME_SWATCH_COLOR } from '@/theme/palette';
import { SidebarMenu, SidebarMenuItem, SidebarMenuButton } from './ui/sidebar';

interface ThemePickerProps {
    isCollapsed?: boolean;
    variant?: 'sidebar' | 'header';
}

export function ThemePicker({ isCollapsed = false, variant = 'sidebar' }: ThemePickerProps) {
    const { t } = useTranslation();

    const { theme, setTheme, themeColor, setThemeColor, density, setDensity } = useStore(
        useShallow((store) => ({
            theme: store.theme,
            setTheme: store.setTheme,
            themeColor: store.themeColor,
            setThemeColor: store.setThemeColor,
            density: store.density,
            setDensity: store.setDensity,
        })),
    );

    return (
        <Popover>
            {variant === 'header' ? (
                <PopoverTrigger asChild>
                    <button
                        type="button"
                        className="h-8 w-10 inline-flex items-center justify-center text-muted-foreground hover:text-foreground transition-colors hover:bg-accent/50 rounded-md"
                        aria-label={t('sidebar.appearance')}
                        title={t('sidebar.appearance')}
                    >
                        <Palette className="h-5 w-5" />
                    </button>
                </PopoverTrigger>
            ) : (
                <SidebarMenu>
                    <SidebarMenuItem>
                        <PopoverTrigger asChild>
                            <SidebarMenuButton
                                tooltip={t('sidebar.appearance')}
                                className="h-10 rounded-lg px-2.5 justify-start gap-3 group-data-[collapsible=icon]:h-10 group-data-[collapsible=icon]:w-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:px-0"
                            >
                                <div className="flex h-7 w-7 shrink-0 items-center justify-center group-data-[collapsible=icon]:h-[18px] group-data-[collapsible=icon]:w-[18px]">
                                    <Palette className="h-[18px] w-[18px] shrink-0" />
                                </div>
                                <span className="truncate group-data-[collapsible=icon]:hidden">{t('sidebar.appearance')}</span>
                            </SidebarMenuButton>
                        </PopoverTrigger>
                    </SidebarMenuItem>
                </SidebarMenu>
            )}

            <PopoverContent
                side={variant === 'header' ? 'bottom' : isCollapsed ? 'right' : 'top'}
                align={variant === 'header' ? 'end' : isCollapsed ? 'end' : 'start'}
                sideOffset={8}
                className="w-64 rounded-xl p-4 shadow-xl"
            >
                <div className="space-y-4">
                    <div className="space-y-1.5">
                        <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.themeMode')}</p>
                        <div className="flex gap-1 bg-muted/40 p-1 rounded-lg">
                            {(['light', 'dark', 'system'] as const).map((mode) => (
                                <Button
                                    key={mode}
                                    variant={theme === mode ? 'secondary' : 'ghost'}
                                    size="icon"
                                    className="h-8 w-full"
                                    onClick={() => setTheme(mode)}
                                    title={t(`common.theme.${mode}`)}
                                    aria-label={t(`common.theme.${mode}`)}
                                    aria-pressed={theme === mode}
                                >
                                    {mode === 'light' && <Sun className="h-4 w-4" />}
                                    {mode === 'dark' && <Moon className="h-4 w-4" />}
                                    {mode === 'system' && <Monitor className="h-4 w-4" />}
                                </Button>
                            ))}
                        </div>
                    </div>
                    <div className="space-y-1.5">
                        <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.accentColor')}</p>
                        <div className="grid grid-cols-5 gap-2">
                            {THEME_COLORS.map((color) => (
                                <button
                                    key={color}
                                    type="button"
                                    onClick={() => setThemeColor(color)}
                                    className={cn(
                                        'h-6 w-6 cursor-pointer rounded-full border shadow-sm transition-transform hover:scale-110 flex items-center justify-center focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                                        themeColor === color && 'ring-2 ring-primary ring-offset-2 ring-offset-popover',
                                    )}
                                    style={{ backgroundColor: THEME_SWATCH_COLOR[color] }}
                                    aria-label={`${t('sidebar.accentColor')} ${color}`}
                                    aria-pressed={themeColor === color}
                                    title={color}
                                >
                                    {themeColor === color && <Check className="h-3 w-3 text-white" />}
                                </button>
                            ))}
                        </div>
                    </div>
                    <div className="space-y-1.5">
                        <p className="text-[10px] font-bold text-muted-foreground uppercase">{t('sidebar.density')}</p>
                        <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted/40 p-1">
                            {(['default', 'compact'] as const).map((item) => {
                                const label = item === 'default'
                                    ? t('sidebar.densityDefault')
                                    : t('sidebar.densityCompact');
                                return (
                                    <Button
                                        key={item}
                                        variant={density === item ? 'secondary' : 'ghost'}
                                        size="sm"
                                        className="h-7 w-full text-xs"
                                        onClick={() => setDensity(item)}
                                        aria-pressed={density === item}
                                    >
                                        {label}
                                    </Button>
                                );
                            })}
                        </div>
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}
