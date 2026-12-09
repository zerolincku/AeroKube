import { createContext, useContext, useEffect, useRef, useState } from 'react';
import type { PointerEvent, ReactNode } from 'react';
import { MoreHorizontal } from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator,
  DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { cn } from '@/lib/utils';

type ActionMenuRenderProps = { closeMenu: () => void };
type ActionMenuHoverContextValue = { cancelClose: () => void; scheduleClose: () => void };

const ActionMenuHoverContext = createContext<ActionMenuHoverContextValue | null>(null);

export type ActionMenuProps = {
  ariaLabel?: string;
  trigger?: ReactNode;
  triggerClassName?: string;
  contentClassName?: string;
  align?: 'start' | 'center' | 'end';
  sideOffset?: number;
  closeDelay?: number;
  children: ReactNode | ((props: ActionMenuRenderProps) => ReactNode);
};

export type ActionMenuItemProps = React.ComponentProps<typeof DropdownMenuItem> & {
  icon?: ReactNode;
  trailing?: ReactNode;
};

export type ActionMenuSubmenuProps = {
  icon?: ReactNode;
  label: ReactNode;
  disabled?: boolean;
  title?: string;
  panelClassName?: string;
  children: ReactNode;
};

export function ActionMenu({
  ariaLabel, trigger, triggerClassName, contentClassName,
  align = 'end', sideOffset = 4, closeDelay = 120, children,
}: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  const closeTimerRef = useRef<number | null>(null);
  const hoverOpenedRef = useRef(false);
  const triggerContainerRef = useRef<HTMLSpanElement | null>(null);

  const cancelClose = () => {
    if (closeTimerRef.current !== null) { window.clearTimeout(closeTimerRef.current); closeTimerRef.current = null; }
  };
  const scheduleClose = () => {
    cancelClose();
    closeTimerRef.current = window.setTimeout(() => { closeTimerRef.current = null; setOpen(false); }, closeDelay);
  };

  useEffect(() => { if (!open) cancelClose(); }, [open]);
  useEffect(() => () => cancelClose(), []);

  const handlePointerEnter = (e: PointerEvent) => {
    if (e.pointerType === 'touch') return;
    cancelClose();
    if (!open) { hoverOpenedRef.current = true; setOpen(true); }
  };
  const handlePointerLeave = (e: PointerEvent) => {
    if (e.pointerType !== 'touch') scheduleClose();
  };

  return (
    <ActionMenuHoverContext.Provider value={{ cancelClose, scheduleClose }}>
      <DropdownMenu modal={false} open={open} onOpenChange={(next) => { cancelClose(); if (next) hoverOpenedRef.current = false; setOpen(next); }}>
        <span ref={triggerContainerRef} className="inline-flex">
          <DropdownMenuTrigger
            asChild
            onPointerEnter={handlePointerEnter}
            onPointerLeave={handlePointerLeave}
            onPointerDown={(e) => { if (open && e.pointerType !== 'touch') e.preventDefault(); }}
          >
            {trigger ?? (
              <Button variant="ghost" size="icon" className={cn('h-8 w-8 text-muted-foreground hover:text-foreground', triggerClassName)} aria-label={ariaLabel}>
                <MoreHorizontal className="h-4 w-4" />
              </Button>
            )}
          </DropdownMenuTrigger>
        </span>
        <DropdownMenuContent
          align={align}
          sideOffset={sideOffset}
          className={cn('w-44', contentClassName)}
          onPointerEnter={handlePointerEnter}
          onPointerLeave={handlePointerLeave}
          onPointerDownOutside={(e) => { if (e.target instanceof Node && triggerContainerRef.current?.contains(e.target)) e.preventDefault(); }}
          onCloseAutoFocus={(e) => { if (hoverOpenedRef.current) e.preventDefault(); }}
        >
          {typeof children === 'function' ? children({ closeMenu: () => setOpen(false) }) : children}
        </DropdownMenuContent>
      </DropdownMenu>
    </ActionMenuHoverContext.Provider>
  );
}

export function ActionMenuItem({ icon, trailing, className, asChild, children, ...props }: ActionMenuItemProps) {
  if (asChild) {
    return <DropdownMenuItem asChild className={cn('cursor-pointer', className)} {...props}>{children}</DropdownMenuItem>;
  }
  return (
    <DropdownMenuItem className={cn('cursor-pointer', className)} {...props}>
      {icon && <span className="inline-flex h-4 w-4 shrink-0 items-center justify-center">{icon}</span>}
      <span className="flex-1 truncate">{children}</span>
      {trailing && <span className="ml-auto inline-flex h-4 w-4 shrink-0 items-center justify-center text-muted-foreground">{trailing}</span>}
    </DropdownMenuItem>
  );
}

export function ActionMenuSeparator({ className, ...props }: React.ComponentProps<typeof DropdownMenuSeparator>) {
  return <DropdownMenuSeparator className={className} {...props} />;
}

export function ActionMenuSubmenu({ icon, label, disabled = false, title, panelClassName, children }: ActionMenuSubmenuProps) {
  const hover = useContext(ActionMenuHoverContext);
  return (
    <DropdownMenuSub>
      <DropdownMenuSubTrigger disabled={disabled} title={title}>
        {icon && <span className="inline-flex h-4 w-4 shrink-0 items-center justify-center">{icon}</span>}
        <span className="flex-1 truncate">{label}</span>
      </DropdownMenuSubTrigger>
      <DropdownMenuSubContent
        className={panelClassName}
        onPointerEnter={(e) => { if (e.pointerType !== 'touch') hover?.cancelClose(); }}
        onPointerLeave={(e) => { if (e.pointerType !== 'touch') hover?.scheduleClose(); }}
      >
        {children}
      </DropdownMenuSubContent>
    </DropdownMenuSub>
  );
}
