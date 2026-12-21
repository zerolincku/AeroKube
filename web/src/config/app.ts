import type { ThemeColor } from '@/theme/palette';

export const APP_CONFIG = {
  brand: 'AeroKube',
  commandCenter: {
    en: 'AeroKube Container Platform',
    zhCN: 'AeroKube 容器云平台',
  },
  defaultThemeColor: 'zinc' as ThemeColor,
} as const;
