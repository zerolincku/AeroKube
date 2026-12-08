import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Search } from 'lucide-react';
import { useRemote } from '@/hooks/use-remote';
import type { Audit, Page, Query } from '@/api/modules/rbac';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { DateTimeRangePicker, type DateTimeRange } from '@/components/ui/date-time-range-picker';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Empty, ErrorNotice, Modal, PageHeader } from '@/components/rbac/shared';
import { AiSourceBadge } from '@/components/ai/AiSourceBadge';
import {
  auditAction,
  auditActions,
  auditActorShort,
  auditChanges,
  auditEffect,
  auditPeople,
  auditTargetParts,
  safeAuditDetails,
} from './audit-display';

export default function Audits() {
  const { t, i18n } = useTranslation();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [query, setQuery] = useState<Query>({});
  const [action, setAction] = useState('all');
  const [executionSource, setExecutionSource] = useState('all');
  const [range, setRange] = useState<DateTimeRange>();
  const [selected, setSelected] = useState<Audit>();
  const [error, setError] = useState<unknown>();
  const result = useRemote<Page<Audit>>('/rbac/audit-logs', { ...query, page, page_size: size });
  const changes = selected ? auditChanges(selected, t) : [];
  return (
    <div className="ui-page-stack">
      <PageHeader title={t('rbac.audits')} description={t('rbac.auditsDescription')}>
        <Button variant="outline" onClick={result.reload}>
          {t('rbac.refresh')}
        </Button>
      </PageHeader>
      <div className="rounded-lg border bg-card">
        <form
          className="grid items-center gap-3 border-b p-4 sm:grid-cols-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,0.8fr)_minmax(0,1.5fr)_auto]"
          onReset={() => {
            setAction('all');
            setExecutionSource('all');
            setRange(undefined);
            setQuery({});
            setPage(1);
            setError(undefined);
          }}
          onSubmit={(event) => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            const values: Query = {};
            for (const [key, value] of form.entries())
              if (String(value).trim()) values[key] = String(value).trim();
            if (action !== 'all') values.action = action;
            if (executionSource !== 'all') values.execution_source = executionSource;
            if (range) {
              values.from = range.from.toISOString();
              values.to = range.to.toISOString();
            }
            if (values.from && values.to && String(values.from) >= String(values.to)) {
              setError(new Error(t('rbac.dateRangeError')));
              return;
            }
            setError(undefined);
            setQuery(values);
            setPage(1);
          }}
        >
          <Input
            name="search"
            aria-label={t('rbac.audit.search')}
            placeholder={t('rbac.audit.search')}
          />
          <Select value={action} onValueChange={setAction}>
            <SelectTrigger id="audit-action" aria-label={t('rbac.action')} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('rbac.audit.allActions')}</SelectItem>
              {auditActions.map((value) => (
                <SelectItem key={value} value={value}>{auditAction(value, t)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={executionSource} onValueChange={setExecutionSource}>
            <SelectTrigger id="audit-source" aria-label={t('ai.audit.sourceLabel')} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('ai.audit.sourceAll')}</SelectItem>
              <SelectItem value="human">{t('ai.audit.sourceHuman')}</SelectItem>
              <SelectItem value="ai">{t('ai.audit.sourceAI')}</SelectItem>
              <SelectItem value="mcp">{t('ai.audit.sourceMCP')}</SelectItem>
            </SelectContent>
          </Select>
          <div className="sm:col-span-2 xl:col-span-1">
            <DateTimeRangePicker label={t('dateTime.range')} value={range} onChange={setRange} hideLabel />
          </div>
          <div className="flex gap-2 sm:col-span-2 xl:col-span-1">
            <Button type="submit" variant="outline">
              <Search className="size-4" />
              {t('rbac.search')}
            </Button>
            <Button
              type="reset"
              variant="outline"
            >
              {t('rbac.clear')}
            </Button>
          </div>
        </form>
        {Boolean(error || result.error) && <div className="p-4">
          <ErrorNotice error={error || result.error} retry={result.reload} />
        </div>}
        {!result.loading && result.error ? null : result.loading || !result.data?.items.length ? (
          <Empty loading={result.loading} />
        ) : (
          <>
          <div className="divide-y md:hidden">
            {result.data.items.map((audit) => (
              <article key={audit.id} className="space-y-3 p-4 text-sm">
                <div className="flex items-start justify-between gap-3">
                  <div><h2 className="font-medium">{auditAction(audit.action, t)}</h2><p className="text-xs text-muted-foreground">{new Date(audit.created_at).toLocaleString(i18n.language)}</p></div>
                  <Button size="sm" variant="ghost" onClick={() => setSelected(audit)}>{t('rbac.details')}</Button>
                </div>
                <dl className="space-y-2 break-words">
                  <div>
                    <dt className="text-muted-foreground">{t('rbac.audit.actor')}</dt>
                    <dd className="flex flex-wrap items-center gap-1.5">
                      <span title={auditActorShort(audit, t).title}>{auditActorShort(audit, t).label}</span>
                      <AiSourceBadge source={audit.execution_source} />
                    </dd>
                  </div>
                  <div>
                    <dt className="text-muted-foreground">{t('rbac.audit.target')}</dt>
                    <dd>
                      {(() => {
                        const target = auditTargetParts(audit, t);
                        return (
                          <div className="min-w-0" title={target.full}>
                            <div className="truncate font-medium text-foreground">{target.primary}</div>
                            {target.secondary && (
                              <div className="truncate text-xs text-muted-foreground">{target.secondary}</div>
                            )}
                          </div>
                        );
                      })()}
                    </dd>
                  </div>
                  <div><dt className="text-muted-foreground">{t('rbac.audit.summary')}</dt><dd>{auditChanges(audit, t).map((change) => change.field).join(', ') || auditEffect(audit, t) || '—'}</dd></div>
                </dl>
              </article>
            ))}
          </div>
          <div className="hidden md:block">
            <Table className="min-w-[800px]">
              <TableHeader>
                <TableRow>
                  {['created', 'action', 'audit.actor', 'audit.target', 'audit.summary', 'details'].map((key) => (
                    <TableHead key={key}>
                      {t(`rbac.${key}`)}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {result.data.items.map((audit) => (
                  <TableRow key={audit.id}>
                    <TableCell className="whitespace-nowrap">
                      {new Date(audit.created_at).toLocaleString(i18n.language)}
                    </TableCell>
                    <TableCell>{auditAction(audit.action, t)}</TableCell>
                    <TableCell className="whitespace-nowrap">
                      <div className="flex items-center gap-1.5">
                        <span className="font-medium text-foreground" title={auditActorShort(audit, t).title}>
                          {auditActorShort(audit, t).label}
                        </span>
                        <AiSourceBadge source={audit.execution_source} />
                      </div>
                    </TableCell>
                    <TableCell className="max-w-[300px]">
                      {(() => {
                        const target = auditTargetParts(audit, t);
                        return (
                          <div className="min-w-0 space-y-0.5" title={target.full}>
                            <div className="truncate font-mono text-xs font-medium text-foreground">
                              {target.primary}
                            </div>
                            {target.secondary && (
                              <div className="truncate text-[11px] text-muted-foreground">
                                {target.secondary}
                              </div>
                            )}
                          </div>
                        );
                      })()}
                    </TableCell>
                    <TableCell className="max-w-64 whitespace-normal text-muted-foreground">
                      {auditChanges(audit, t).map((change) => change.field).join(', ') || auditEffect(audit, t) || '—'}
                    </TableCell>
                    <TableCell>
                      <Button size="sm" variant="ghost" onClick={() => setSelected(audit)}>
                        {t('rbac.details')}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
          </>
        )}
        <ServerPaginationBar
          page={page}
          pageSize={size}
          total={result.data?.total || 0}
          onPageChange={setPage}
          onPageSizeChange={(nextSize) => {
            setSize(nextSize);
            setPage(1);
          }}
        />
      </div>
      {selected && (
        <Modal title={t('rbac.details')} close={() => setSelected(undefined)}>
          <dl className="grid gap-3 text-sm sm:grid-cols-2">
            {[
              [t('rbac.action'), auditAction(selected.action, t)],
              [t('rbac.created'), new Date(selected.created_at).toLocaleString(i18n.language)],
              [t('rbac.audit.actor'), (
                <span key="actor" className="inline-flex flex-wrap items-center gap-1.5">
                  <span>{auditPeople(selected, t).actor}</span>
                  <AiSourceBadge source={selected.execution_source} />
                </span>
              )],
              [t('rbac.audit.target'), auditPeople(selected, t).target],
            ].map(([label, value], idx) => <div key={idx} className="min-w-0"><dt className="text-muted-foreground">{label}</dt><dd className="break-words">{value}</dd></div>)}
          </dl>
          <p className="text-xs text-muted-foreground">{t('rbac.audit.history')}</p>
          {auditEffect(selected, t) && <p className="text-sm">{auditEffect(selected, t)}</p>}
          {changes.length ? (
            <div className="space-y-3">
              {changes.map((change) => (
                <section key={change.field} className="rounded-lg border p-3 text-sm">
                  <h3 className="mb-2 font-medium">{change.field}</h3>
                  <dl className="grid gap-3 sm:grid-cols-2">
                    <div className="min-w-0"><dt className="text-xs text-muted-foreground">{t('rbac.audit.before')}</dt><dd className="whitespace-pre-wrap break-words">{change.before}</dd></div>
                    <div className="min-w-0"><dt className="text-xs text-muted-foreground">{t('rbac.audit.after')}</dt><dd className="whitespace-pre-wrap break-words">{change.after}</dd></div>
                  </dl>
                </section>
              ))}
            </div>
          ) : !auditEffect(selected, t) && <p className="text-sm text-muted-foreground">{t('rbac.audit.noChanges')}</p>}
          <details>
            <summary className="cursor-pointer text-sm">{t('rbac.audit.technical')}</summary>
            <pre className="mt-3 max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted p-4 text-xs">
              {JSON.stringify({ id: selected.id, action: selected.action, actor_id: selected.actor_id,
                target_id: selected.target_id, request_id: selected.request_id,
                details: safeAuditDetails(selected.details) }, null, 2)}
            </pre>
          </details>
        </Modal>
      )}
    </div>
  );
}
