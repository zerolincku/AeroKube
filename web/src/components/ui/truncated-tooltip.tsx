import { useRef, useState } from 'react';
import { cn } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';

function isElementOverflowed(el: HTMLElement | null, text: string): boolean {
  if (!el || !text) return false;
  if (el.clientWidth > 0 || el.scrollWidth > 0) {
    return el.scrollWidth - el.clientWidth > 1;
  }
  // jsdom 无实际排版宽度，回退到文本长度判定以便单测可覆盖 Tooltip 行为
  return text.length > 24;
}

/**
 * 带自动溢出检测的截断徽章：仅当文本因宽度不足出现省略号时，悬停或聚焦展示完整内容 Tooltip。
 */
export function TruncatedBadge({
  text,
  variant = 'outline',
  className,
}: {
  text: string;
  variant?: 'default' | 'secondary' | 'destructive' | 'outline' | 'ghost' | 'link';
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const textRef = useRef<HTMLSpanElement>(null);

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setOpen(false);
      return;
    }
    if (isElementOverflowed(textRef.current, text)) {
      setOpen(true);
    }
  };

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip open={open} onOpenChange={handleOpenChange}>
        <TooltipTrigger asChild>
          <Badge
            variant={variant}
            className={cn('max-w-full justify-start', className)}
          >
            <span ref={textRef} className="min-w-0 truncate">
              {text}
            </span>
          </Badge>
        </TooltipTrigger>
        <TooltipContent
          side="top"
          sideOffset={6}
          className="max-w-md break-all font-mono text-xs leading-relaxed"
        >
          {text}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

/**
 * 带自动溢出检测的单行截断文本（支持纯文本与按钮点击场景）：仅在发生省略时显示完整 Tooltip。
 */
export function TruncatedText({
  text,
  className,
  mono = false,
  onClick,
}: {
  text: string;
  className?: string;
  mono?: boolean;
  onClick?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const textRef = useRef<HTMLSpanElement>(null);

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setOpen(false);
      return;
    }
    if (isElementOverflowed(textRef.current, text)) {
      setOpen(true);
    }
  };

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip open={open} onOpenChange={handleOpenChange}>
        <TooltipTrigger asChild>
          {onClick ? (
            <button
              type="button"
              onClick={onClick}
              className={cn(
                'block max-w-full cursor-pointer truncate text-left text-primary transition-colors hover:text-primary/80 hover:underline',
                mono && 'font-mono',
                className,
              )}
            >
              <span ref={textRef} className="block truncate">
                {text}
              </span>
            </button>
          ) : (
            <span
              ref={textRef}
              className={cn('block max-w-full truncate', mono && 'font-mono', className)}
            >
              {text}
            </span>
          )}
        </TooltipTrigger>
        <TooltipContent
          side="top"
          sideOffset={6}
          className={cn(
            'max-w-md break-all text-xs leading-relaxed',
            mono && 'font-mono',
          )}
        >
          {text}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}
