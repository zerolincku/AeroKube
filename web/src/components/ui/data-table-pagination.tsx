import { useTranslation } from 'react-i18next';
import { CardFooter } from './card';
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
import { type UseDataTableResult } from '@/hooks/use-data-table';

interface DataTablePaginationProps<T> {
  table: UseDataTableResult<T>;
  className?: string;
}

export function DataTablePagination<T>({ table, className }: DataTablePaginationProps<T>) {
  return (
    <Pagination className={className}>
      <PaginationContent>
        <PaginationItem>
          <PaginationPrevious
            onClick={() => table.setPage(table.currentPage - 1)}
            className={table.currentPage === 1 ? 'pointer-events-none opacity-50' : 'cursor-pointer'}
          />
        </PaginationItem>
        {table.paginationTokens.map((token, index) =>
          typeof token === 'number' ? (
            <PaginationItem key={`page-${token}`}>
              <PaginationLink
                isActive={table.currentPage === token}
                onClick={() => table.setPage(token)}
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
            onClick={() => table.setPage(table.currentPage + 1)}
            className={
              table.currentPage === table.totalPages ? 'pointer-events-none opacity-50' : 'cursor-pointer'
            }
          />
        </PaginationItem>
      </PaginationContent>
    </Pagination>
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
