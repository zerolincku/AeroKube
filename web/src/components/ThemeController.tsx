import { useEffect } from 'react';
import { useStore } from '@/store/useStore';
import { useShallow } from 'zustand/react/shallow';
import {
    THEME_PRIMARY_HSL,
    THEME_PRIMARY_HSL_DARK,
    THEME_PRIMARY_FOREGROUND_HSL,
    THEME_PRIMARY_FOREGROUND_HSL_DARK,
} from '@/theme/palette';

export default function ThemeController() {
    const { theme, themeColor, density } = useStore(
        useShallow((store) => ({
            theme: store.theme,
            themeColor: store.themeColor,
            density: store.density,
        })),
    );

    // Handle Light/Dark/System Mode & Theme Colors together so dark primary adjusts accurately
    useEffect(() => {
        const root = window.document.documentElement;

        const applyTheme = (systemDark: boolean) => {
            const isDark = theme === 'dark' || (theme === 'system' && systemDark);
            root.classList.remove('light', 'dark');
            root.classList.add(isDark ? 'dark' : 'light');

            const hsl = isDark ? THEME_PRIMARY_HSL_DARK[themeColor] : THEME_PRIMARY_HSL[themeColor];
            const fgHsl = isDark
                ? THEME_PRIMARY_FOREGROUND_HSL_DARK[themeColor]
                : THEME_PRIMARY_FOREGROUND_HSL[themeColor];

            root.style.setProperty('--primary', hsl);
            root.style.setProperty('--primary-foreground', fgHsl);
            root.style.setProperty('--ring', hsl);
            root.style.setProperty('--sidebar-primary', hsl);
        };

        const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
        const handleChange = (e: MediaQueryListEvent) => {
            if (theme === 'system') {
                applyTheme(e.matches);
            }
        };

        applyTheme(mediaQuery.matches);

        if (theme === 'system') {
            mediaQuery.addEventListener('change', handleChange);
            return () => mediaQuery.removeEventListener('change', handleChange);
        }
    }, [theme, themeColor]);

    // Handle UI Density (default | compact)
    useEffect(() => {
        const root = window.document.documentElement;
        if (density === 'compact') {
            root.dataset.density = 'compact';
        } else {
            delete root.dataset.density;
        }
    }, [density]);

    return null;
}
