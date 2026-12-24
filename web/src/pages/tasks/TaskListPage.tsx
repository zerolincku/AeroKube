import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, ListChecks, RefreshCw } from 'lucide-react';
import { tasksApi, type AsyncTask } from '@/api/modules/tasks';
import { ErrorNotice, PageHeader } from '@/components/rbac/shared';
import { AutoRefreshControl, K8sDataTable, SearchInput, SelectFilter, type AutoRefreshInterval, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { formatDateTime } from '@/lib/format';
import { useCloseOnAiOpen } from '@/hooks/use-close-on-ai-open';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';

const formatJson = (val: unknown) => {
  if (val === null || val === undefined) return '—';
  try { return JSON.stringify(val, null, 2); } catch { return String(val); }
};

export default function TaskListPage() {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [statusFilter, setStatusFilter] = useState('all');
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedTask, setSelectedTask] = useState<AsyncTask | null>(null);
  useCloseOnAiOpen(Boolean(selectedTask), () => setSelectedTask(null));

  const fetcher = useCallback(
    () => tasksApi.list({ page, page_size: pageSize, status: statusFilter === 'all' ? undefined : statusFilter, search: debouncedSearch.trim() || undefined }),
    [page, pageSize, statusFilter, debouncedSearch],
  );
  const { data, loading, error, refetch } = useFetchData(fetcher, { requestKey: `tasks:${page}:${pageSize}:${statusFilter}:${debouncedSearch}` });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  const columns: K8sColumn<AsyncTask>[] = [
    { header: t('tasks.columns.type'), cellClassName: 'font-mono text-xs', render: (task) => task.type },
    { header: t('tasks.columns.target'), cellClassName: 'max-w-[220px] truncate text-sm', render: (task) => task.target || '—' },
    { header: t('tasks.columns.status'), render: (task) => <StatusBadge status={task.status} label={t(`tasks.statuses.${task.status}`, task.status)} /> },
    {
      header: t('tasks.columns.progress'), headClassName: 'w-[140px]',
      render: (task) => <div className="flex items-center gap-2"><Progress value={task.progress} className="h-1.5 w-20" /><span className="text-xs tabular-nums text-muted-foreground">{task.progress}%</span></div>,
    },
    { header: t('tasks.columns.operator'), cellClassName: 'text-sm text-muted-foreground', render: (task) => task.created_by_name || '—' },
    { header: t('tasks.columns.createdAt'), cellClassName: 'text-xs text-muted-foreground tabular-nums', render: (task) => formatDateTime(task.created_at) },
    {
      header: t('tasks.columns.action'), headClassName: 'pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (task) => <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setSelectedTask(task)}><Eye className="mr-1 h-3.5 w-3.5" />{t('tasks.viewDetail')}</Button>,
    },
  ];

  return (
    <div className="space-y-5">
      <PageHeader title={t('tasks.title')} description={t('tasks.description')}>
        <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} />
        <Button variant="outline" size="sm" onClick={() => void refetch()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />{t('common.refresh')}
        </Button>
      </PageHeader>
      {error && <ErrorNotice error={error} retry={() => void refetch()} />}

      <Card className="shadow-none">
        <CardContent className="flex flex-wrap items-center gap-3 p-4">
          <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('tasks.searchPlaceholder')} className="min-w-[220px] flex-1 max-w-sm" />
          <SelectFilter
            value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('tasks.statusFilter')} width="w-[160px]"
            options={(['all', 'pending', 'running', 'succeeded', 'failed'] as const).map((s) => ({ value: s, label: t(`tasks.statuses.${s}`) }))}
          />
        </CardContent>
      </Card>

      <Card className="shadow-none">
        <CardContent className="p-0">
          <K8sDataTable columns={columns} items={items} rowKey={(task) => task.id} loading={loading} minWidth="min-w-[880px]" emptyIcon={<ListChecks className="h-8 w-8 text-muted-foreground/60" />} emptyTitle={t('tasks.emptyTitle')} emptyDescription={t('tasks.emptyDescription')} />
          <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} />
        </CardContent>
      </Card>

      <Sheet open={Boolean(selectedTask)} onOpenChange={(o) => !o && setSelectedTask(null)}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
          {selectedTask && (
            <>
              <SheetHeader>
                <SheetTitle>{t('tasks.detailTitle')}</SheetTitle>
                <SheetDescription className="font-mono text-xs">{selectedTask.id}</SheetDescription>
              </SheetHeader>
              <div className="mt-5 space-y-4 text-sm">
                <div className="grid grid-cols-2 gap-3 rounded-md border p-3">
                  <div><div className="text-xs text-muted-foreground">{t('tasks.columns.type')}</div><div className="mt-0.5 font-mono text-xs">{selectedTask.type}</div></div>
                  <div><div className="text-xs text-muted-foreground">{t('tasks.columns.status')}</div><div className="mt-0.5"><StatusBadge status={selectedTask.status} label={t(`tasks.statuses.${selectedTask.status}`, selectedTask.status)} /></div></div>
                  <div><div className="text-xs text-muted-foreground">{t('tasks.columns.target')}</div><div className="mt-0.5 break-all">{selectedTask.target || '—'}</div></div>
                  <div><div className="text-xs text-muted-foreground">{t('tasks.columns.operator')}</div><div className="mt-0.5">{selectedTask.created_by_name || '—'}</div></div>
                </div>
                {selectedTask.error_message && (
                  <div className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive">
                    <div className="mb-1 font-medium">{t('tasks.errorLabel')}</div>
                    <pre className="whitespace-pre-wrap font-mono">{selectedTask.error_message}</pre>
                  </div>
                )}
                {([['tasks.payloadLabel', selectedTask.payload, 'max-h-52'], ['tasks.resultLabel', selectedTask.result, 'max-h-64']] as const).map(([label, val, h]) => (
                  <div key={label}>
                    <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t(label)}</div>
                    <pre className={`${h} overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs`}>{formatJson(val)}</pre>
                  </div>
                ))}
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>
    </div>
  );
}
