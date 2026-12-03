import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CardFooter } from './card';
import { Input } from './input';
import {
  Pagination,
  PaginationContent,
  PaginationEllipsis,
  PaginationItem,
  PaginationLink,
  PaginationNext,
  PaginationPrevious,
} from './pagination';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './select';
import { buildPaginationTokens } from '@/lib/pagination';
import { type UseDataTableResult } from '@/hooks/use-data-table';
import { cn } from '@/lib/utils';

interface DataTablePaginationProps<T> {
  table: UseDataTableResult<T>;
  className?: string;
}

function scrollPageToTop(anchorEl?: HTMLElement | null) {
  if (anchorEl?.closest('[role="dialog"]')) {
    return;
  }
  const main = anchorEl?.closest('main') ?? document.querySelector('main');
  if (main && typeof main.scrollTo === 'function') {
    main.scrollTo({ top: 0, behavior: 'smooth' });
    return;
  }
  if (typeof window !== 'undefined' && typeof window.scrollTo === 'function') {
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }
}

export function DataTablePagination<T>({ table, className }: DataTablePaginationProps<T>) {
  const navRef = useRef<HTMLDivElement | null>(null);
  const goTo = (nextPage: number) => {
    table.setPage(nextPage);
    scrollPageToTop(navRef.current);
  };

  return (
    <div ref={navRef}>
      <Pagination className={className}>
        <PaginationContent>
          <PaginationItem>
            <PaginationPrevious
              onClick={() => goTo(table.currentPage - 1)}
              className={table.currentPage === 1 ? 'pointer-events-none opacity-50' : 'cursor-pointer'}
            />
          </PaginationItem>
          {table.paginationTokens.map((token, index) =>
            typeof token === 'number' ? (
              <PaginationItem key={`page-${token}`}>
                <PaginationLink
                  isActive={table.currentPage === token}
                  onClick={() => goTo(token)}
                >
                  {token}
                </PaginationLink>
              </PaginationItem>
            ) : (
              <PaginationItem key={`ellipsis-${index}`}>
                <PaginationEllipsis />
              </PaginationItem>
            )
          )}
          <PaginationItem>
            <PaginationNext
              onClick={() => goTo(table.currentPage + 1)}
              className={
                table.currentPage === table.totalPages ? 'pointer-events-none opacity-50' : 'cursor-pointer'
              }
            />
          </PaginationItem>
        </PaginationContent>
      </Pagination>
    </div>
  );
}

interface DataTableFooterProps<T> {
  table: UseDataTableResult<T>;
  showingText: string;
}

export function DataTableFooter<T>({ table, showingText }: DataTableFooterProps<T>) {
  const { t } = useTranslation();

  return (
    <CardFooter className="flex flex-col sm:flex-row items-center justify-between gap-4 border-t p-[var(--ui-panel-padding)]">
      <div className="flex flex-col sm:flex-row items-center gap-4 text-xs font-medium text-muted-foreground">
        <div className="flex items-center gap-2">
          <span>{t('common.actions.show')}</span>
          <div className="w-20">
            <Select value={table.pageSizeValue} onValueChange={table.setPageSizeValue}>
              <SelectTrigger className="h-8">
                <SelectValue placeholder={String(table.pageSize)} />
              </SelectTrigger>
              <SelectContent side="top">
                {table.pageSizeOptions.map((size) => (
                  <SelectItem key={size} value={String(size)}>
                    {size}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <span>{t('common.actions.perPage')}</span>
        </div>
        <span className="opacity-70">{showingText}</span>
      </div>

      <DataTablePagination table={table} className="mx-0 w-auto justify-end" />
    </CardFooter>
  );
}

const DEFAULT_PAGE_SIZE_OPTIONS = [10, 20, 50, 100];

export interface ServerPaginationBarProps {
  page: number;
  pageSize: number;
  total: number;
  pageSizeOptions?: number[];
  onPageChange: (page: number) => void;
  onPageSizeChange?: (pageSize: number) => void;
  className?: string;
}

/**
 * 统一服务端分页栏：支持总条数展示、每页条数切换（10/20/50/100）、页码点击切换与直接输入页码跳转。
 */
export function ServerPaginationBar({
  page,
  pageSize,
  total,
  pageSizeOptions = DEFAULT_PAGE_SIZE_OPTIONS,
  onPageChange,
  onPageSizeChange,
  className,
}: ServerPaginationBarProps) {
  const { t } = useTranslation();
  const [jumpInput, setJumpInput] = useState('');
  const barRef = useRef<HTMLDivElement | null>(null);

  const totalPages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)));
  const safePage = Math.min(Math.max(1, page), totalPages);
  const tokens = buildPaginationTokens(safePage, totalPages);

  const changePage = (target: number) => {
    onPageChange(target);
    scrollPageToTop(barRef.current);
  };

  const commitJump = () => {
    const raw = jumpInput.trim();
    if (!raw) return;
    const parsed = Number.parseInt(raw, 10);
    setJumpInput('');
    if (Number.isNaN(parsed)) return;
    const target = Math.min(Math.max(1, parsed), totalPages);
    if (target !== safePage) {
      changePage(target);
    }
  };

  return (
    <div
      ref={barRef}
      className={cn(
        'flex flex-col gap-3 border-t px-4 py-3 text-xs text-muted-foreground sm:flex-row sm:items-center sm:justify-between',
        className,
      )}
    >
      <div className="flex flex-wrap items-center gap-3">
        <span>{t('common.pagination.total', { total })}</span>
        {onPageSizeChange && (
          <div className="w-28">
            <Select
              value={String(pageSize)}
              onValueChange={(value) => {
                const nextSize = Number.parseInt(value, 10);
                if (!Number.isNaN(nextSize) && nextSize > 0) {
                  onPageSizeChange(nextSize);
                  scrollPageToTop(barRef.current);
                }
              }}
            >
              <SelectTrigger aria-label={t('rbac.pageSize')} className="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent side="top">
                {pageSizeOptions.map((size) => (
                  <SelectItem key={size} value={String(size)}>
                    {t('common.pagination.perPageOption', { size })}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-3 sm:justify-end">
        <Pagination className="mx-0 w-auto">
          <PaginationContent>
            <PaginationItem>
              <PaginationPrevious
                disabled={safePage <= 1}
                onClick={() => safePage > 1 && changePage(safePage - 1)}
                className={safePage <= 1 ? 'pointer-events-none opacity-50' : 'cursor-pointer'}
              />
            </PaginationItem>
            {tokens.map((token, index) =>
              typeof token === 'number' ? (
                <PaginationItem key={`page-${token}`}>
                  <PaginationLink
                    isActive={safePage === token}
                    onClick={() => token !== safePage && changePage(token)}
                    className="cursor-pointer"
                  >
                    {token}
                  </PaginationLink>
                </PaginationItem>
              ) : (
                <PaginationItem key={`ellipsis-${index}`}>
                  <PaginationEllipsis />
                </PaginationItem>
              ),
            )}
            <PaginationItem>
              <PaginationNext
                disabled={safePage >= totalPages}
                onClick={() => safePage < totalPages && changePage(safePage + 1)}
                className={
                  safePage >= totalPages ? 'pointer-events-none opacity-50' : 'cursor-pointer'
                }
              />
            </PaginationItem>
          </PaginationContent>
        </Pagination>

        {totalPages > 1 && (
          <div className="flex items-center gap-1.5">
            <span>{t('common.pagination.jumpTo')}</span>
            <Input
              type="number"
              min={1}
              max={totalPages}
              value={jumpInput}
              onChange={(e) => setJumpInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  commitJump();
                }
              }}
              onBlur={commitJump}
              placeholder={String(safePage)}
              aria-label={t('common.pagination.jumpTo')}
              className="h-8 w-14 px-2 text-center text-xs [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
            />
            {t('common.pagination.pageUnit') && <span>{t('common.pagination.pageUnit')}</span>}
          </div>
        )}
      </div>
    </div>
  );
}
