import { cn } from '@/lib/utils';

interface BrandMarkProps {
  size?: 'xs' | 'sm' | 'md' | 'lg';
  className?: string;
}

const SIZE_CLASSES = {
  xs: 'h-5 w-5',
  sm: 'h-7 w-7',
  md: 'h-8 w-8',
  lg: 'h-11 w-11',
} as const;

const ICON_SIZE_CLASSES = {
  xs: 'h-5 w-5',
  sm: 'h-6 w-6',
  md: 'h-7 w-7',
  lg: 'h-10 w-10',
} as const;

/**
 * AeroKube 品牌徽标：参考 @aero/ui AeroBrandMark 统一透明底蓝色单线六边形集群线框。
 */
export function BrandMark({ size = 'md', className }: BrandMarkProps) {
  return (
    <div
      className={cn(
        'relative flex shrink-0 items-center justify-center bg-transparent text-blue-600 transition-colors dark:text-blue-400',
        SIZE_CLASSES[size],
        className,
      )}
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="round"
        strokeLinejoin="round"
        className={ICON_SIZE_CLASSES[size]}
        aria-hidden="true"
      >
        <path d="M12 2.5 20.2 7.25v9.5L12 21.5l-8.2-4.75v-9.5L12 2.5Z" />
        <circle cx="12" cy="12" r="2.1" />
        <path d="M13.82 10.95 20.2 7.25" />
        <path d="M10.18 10.95 3.8 7.25" />
        <path d="M12 14.1v7.4" />
      </svg>
    </div>
  );
}
