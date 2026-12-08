import type { StateCreator } from 'zustand';
import { toast } from 'sonner';
import { APP_CONFIG } from '@/config/app';
import type { ThemeColor, ThemeDensity } from '@/theme/palette';

export interface Toast {
  title?: string;
  description: string;
  variant?: 'default' | 'destructive' | 'success';
}

export type Theme = 'light' | 'dark' | 'system';

export interface UiSlice {
  addToast: (data: Toast) => void;
  theme: Theme;
  themeColor: ThemeColor;
  density: ThemeDensity;
  activeClusterId: string;
  activeNamespace: string;
  setTheme: (theme: Theme) => void;
  setThemeColor: (color: ThemeColor) => void;
  setDensity: (density: ThemeDensity) => void;
  setActiveClusterContext: (clusterId: string, namespace?: string) => void;
}

export const createUiSlice: StateCreator<UiSlice, [], [], UiSlice> = (set) => ({
  addToast: (data) => {
    const { title, description, variant } = data;
    if (variant === 'success') {
      toast.success(title || 'Success', { description });
    } else if (variant === 'destructive') {
      toast.error(title || 'Error', { description });
    } else {
      toast(title || 'Notification', { description });
    }
  },

  theme: 'system',
  themeColor: APP_CONFIG.defaultThemeColor,
  density: 'default',
  activeClusterId: '',
  activeNamespace: '_all',
  setTheme: (theme) => set({ theme }),
  setThemeColor: (themeColor) => set({ themeColor }),
  setDensity: (density) => set({ density }),
  setActiveClusterContext: (activeClusterId, activeNamespace) =>
    set((state) => ({
      activeClusterId,
      activeNamespace: activeNamespace ?? state.activeNamespace,
    })),
});
