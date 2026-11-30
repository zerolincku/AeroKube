import { cn } from '@/lib/utils';

interface BrandMarkProps {
  size?: 'sm' | 'md' | 'lg';
  className?: string;
}

const SIZE_CLASSES = {
  sm: 'h-7 w-7 rounded-lg',
  md: 'h-8 w-8 rounded-lg',
  lg: 'h-12 w-12 rounded-2xl',
} as const;

const ICON_SIZE_CLASSES = {
  sm: 'h-4 w-4',
  md: 'h-[18px] w-[18px]',
  lg: 'h-6 w-6',
} as const;

/**
 * AeroKube 品牌徽标：融合 Kubernetes 六边形节点与 Aero 云翼几何轮廓。
 */
export function BrandMark({ size = 'md', className }: BrandMarkProps) {
  return (
    <div
      className={cn(
        'relative flex shrink-0 items-center justify-center bg-gradient-to-br from-primary to-primary/80 text-primary-foreground shadow-sm ring-1 ring-inset ring-white/15',
        SIZE_CLASSES[size],
        className,
      )}
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
        className={ICON_SIZE_CLASSES[size]}
        aria-hidden="true"
      >
        <path d="M12 2.5 20 7v10l-8 4.5L4 17V7l8-4.5Z" />
        <path d="M12 7.5 16 9.8v4.4L12 16.5 8 14.2V9.8l4-2.3Z" />
        <path d="M12 2.5v5" />
        <path d="M20 7l-4 2.8" />
        <path d="M4 7l4 2.8" />
      </svg>
    </div>
  );
}
