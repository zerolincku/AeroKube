import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, ListChecks, RefreshCw, Search } from 'lucide-react';
import { tasksApi, type AsyncTask } from '@/api/modules/tasks';
import { ErrorNotice, PageHeader } from '@/components/rbac/shared';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Progress } from '@/components/ui/progress';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { DataTableEmptyRow, DataTableLoadingRow } from '@/components/ui/data-table-state';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { formatDateTime } from '@/lib/format';
import { useDebouncedValue } from '@/hooks/use-debounced-value';

export default function TaskListPage() {
  const { t } = useTranslation();
  const [items, setItems] = useState<AsyncTask[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [statusFilter, setStatusFilter] = useState('all');
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selectedTask, setSelectedTask] = useState<AsyncTask | null>(null);

  const loadTasks = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await tasksApi.list({
        page,
        page_size: pageSize,
        status: statusFilter === 'all' ? undefined : statusFilter,
        search: debouncedSearch.trim() || undefined,
      });
      setItems(res.items ?? []);
      setTotal(res.total ?? 0);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('tasks.loadFailed'));
    } finally {
      setLoading(false);
    }
  }, [page, pageSize, statusFilter, debouncedSearch, t]);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (active) {
        void loadTasks();
      }
    });
    return () => {
      active = false;
    };
  }, [loadTasks]);

  const formatJson = (val: unknown) => {
    if (val === null || val === undefined) return '—';
    try {
      return JSON.stringify(val, null, 2);
    } catch {
      return String(val);
    }
  };

  return (
    <div className="space-y-5">
      <PageHeader title={t('tasks.title')} description={t('tasks.description')}>
        <Button variant="outline" size="sm" onClick={() => void loadTasks()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </Button>
      </PageHeader>

      {error && <ErrorNotice error={error} retry={() => void loadTasks()} />}

      <Card className="shadow-none">
        <CardContent className="flex flex-wrap items-center gap-3 p-4">
          <div className="relative min-w-[220px] flex-1 max-w-sm">
            <Search className="pointer-events-none absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder={t('tasks.searchPlaceholder')}
              className="pl-8"
            />
          </div>
          <Select
            value={statusFilter}
            onValueChange={(val) => {
              setStatusFilter(val);
              setPage(1);
            }}
          >
            <SelectTrigger className="w-[160px]">
              <SelectValue placeholder={t('tasks.statusFilter')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('tasks.statuses.all')}</SelectItem>
              <SelectItem value="pending">{t('tasks.statuses.pending')}</SelectItem>
              <SelectItem value="running">{t('tasks.statuses.running')}</SelectItem>
              <SelectItem value="succeeded">{t('tasks.statuses.succeeded')}</SelectItem>
              <SelectItem value="failed">{t('tasks.statuses.failed')}</SelectItem>
            </SelectContent>
          </Select>
        </CardContent>
      </Card>

      <Card className="shadow-none">
        <CardContent className="p-0">
          <div className="overflow-x-auto">
            <Table className="min-w-[880px]">
              <TableHeader>
                <TableRow className="bg-muted/30">
                  <TableHead>{t('tasks.columns.type')}</TableHead>
                  <TableHead>{t('tasks.columns.target')}</TableHead>
                  <TableHead>{t('tasks.columns.status')}</TableHead>
                  <TableHead className="w-[140px]">{t('tasks.columns.progress')}</TableHead>
                  <TableHead>{t('tasks.columns.operator')}</TableHead>
                  <TableHead>{t('tasks.columns.createdAt')}</TableHead>
                  <TableHead className="pr-4 text-right">{t('tasks.columns.action')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading ? (
                  <DataTableLoadingRow colSpan={7} label={t('common.loading')} />
                ) : items.length === 0 ? (
                  <DataTableEmptyRow
                    colSpan={7}
                    icon={<ListChecks className="h-8 w-8 text-muted-foreground/60" />}
                    title={t('tasks.emptyTitle')}
                    description={t('tasks.emptyDescription')}
                  />
                ) : (
                  items.map((task) => (
                    <TableRow key={task.id}>
                      <TableCell className="font-mono text-xs">{task.type}</TableCell>
                      <TableCell className="max-w-[220px] truncate text-sm">{task.target || '—'}</TableCell>
                      <TableCell>
                        <StatusBadge
                          status={task.status}
                          label={t(`tasks.statuses.${task.status}`, task.status)}
                        />
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <Progress value={task.progress} className="h-1.5 w-20" />
                          <span className="text-xs tabular-nums text-muted-foreground">
                            {task.progress}%
                          </span>
                        </div>
                      </TableCell>
                      <TableCell className="text-sm text-muted-foreground">
                        {task.created_by_name || '—'}
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground tabular-nums">
                        {formatDateTime(task.created_at)}
                      </TableCell>
                      <TableCell className="pr-4 text-right">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs"
                          onClick={() => setSelectedTask(task)}
                        >
                          <Eye className="mr-1 h-3.5 w-3.5" />
                          {t('tasks.viewDetail')}
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
          <ServerPaginationBar
            page={page}
            pageSize={pageSize}
            total={total}
            onPageChange={setPage}
            onPageSizeChange={(next) => {
              setPageSize(next);
              setPage(1);
            }}
          />
        </CardContent>
      </Card>

      <Sheet open={Boolean(selectedTask)} onOpenChange={(open) => !open && setSelectedTask(null)}>
        <SheetContent className="w-full sm:max-w-xl overflow-y-auto">
          {selectedTask && (
            <>
              <SheetHeader>
                <SheetTitle>{t('tasks.detailTitle')}</SheetTitle>
                <SheetDescription className="font-mono text-xs">
                  {selectedTask.id}
                </SheetDescription>
              </SheetHeader>
              <div className="mt-5 space-y-4 text-sm">
                <div className="grid grid-cols-2 gap-3 rounded-md border p-3">
                  <div>
                    <div className="text-xs text-muted-foreground">{t('tasks.columns.type')}</div>
                    <div className="mt-0.5 font-mono text-xs">{selectedTask.type}</div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">{t('tasks.columns.status')}</div>
                    <div className="mt-0.5">
                      <StatusBadge
                        status={selectedTask.status}
                        label={t(`tasks.statuses.${selectedTask.status}`, selectedTask.status)}
                      />
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">{t('tasks.columns.target')}</div>
                    <div className="mt-0.5 break-all">{selectedTask.target || '—'}</div>
                  </div>
                  <div>
                    <div className="text-xs text-muted-foreground">{t('tasks.columns.operator')}</div>
                    <div className="mt-0.5">{selectedTask.created_by_name || '—'}</div>
                  </div>
                </div>

                {selectedTask.error_message && (
                  <div className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive">
                    <div className="mb-1 font-medium">{t('tasks.errorLabel')}</div>
                    <pre className="whitespace-pre-wrap font-mono">{selectedTask.error_message}</pre>
                  </div>
                )}

                <div>
                  <div className="mb-1.5 text-xs font-medium text-muted-foreground">
                    {t('tasks.payloadLabel')}
                  </div>
                  <pre className="max-h-52 overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs">
                    {formatJson(selectedTask.payload)}
                  </pre>
                </div>

                <div>
                  <div className="mb-1.5 text-xs font-medium text-muted-foreground">
                    {t('tasks.resultLabel')}
                  </div>
                  <pre className="max-h-64 overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs">
                    {formatJson(selectedTask.result)}
                  </pre>
                </div>
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>
    </div>
  );
}
