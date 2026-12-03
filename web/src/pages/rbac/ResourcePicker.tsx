import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type Kind, type Page, type Resource } from '@/api/modules/rbac';
import { useRemote } from '@/hooks/use-remote';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { Empty, ErrorNotice, Modal, Status } from '@/components/rbac/shared';

export function ResourcePicker({
  kind,
  title,
  choose,
  close,
}: {
  kind: Kind;
  title: string;
  choose: (resource: Resource) => void;
  close: () => void;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(1);
  const result = useRemote<Page<Resource>>(`/rbac/${kind}`, {
    search: query,
    page,
    page_size: 10,
  });
  return (
    <Modal title={title} close={close}>
      <form
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          setPage(1);
          setQuery(search.trim());
        }}
      >
        <Input
          aria-label={t('rbac.search')}
          placeholder={t('rbac.searchPlaceholder')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
        <Button type="submit" variant="outline">
          {t('rbac.search')}
        </Button>
      </form>
      <ErrorNotice error={result.error} retry={result.reload} />
      {result.loading ? (
        <Empty loading />
      ) : (
        <div className="max-h-80 space-y-2 overflow-y-auto">
          {result.data?.items.map((resource) => (
            <button
              key={resource.id}
              aria-label={
                'username' in resource
                  ? `${resource.display_name || resource.username} · ${resource.username}`
                  : `${resource.name} · ${resource.code}`
              }
              className="flex w-full items-center justify-between gap-3 rounded-lg border p-3 text-left hover:bg-muted"
              onClick={() => choose(resource)}
            >
              <span className="min-w-0 break-words text-sm">
                <span className="block font-medium">
                  {'username' in resource
                    ? resource.display_name || resource.username
                    : resource.name}
                </span>
                <span className="text-xs text-muted-foreground">
                  {'username' in resource ? resource.username : resource.code}
                </span>
              </span>
              <Status enabled={resource.enabled} />
            </button>
          ))}
          {!result.error && !result.data?.items.length && <Empty />}
        </div>
      )}
      <ServerPaginationBar
        page={page}
        pageSize={10}
        total={result.data?.total || 0}
        onPageChange={setPage}
      />
    </Modal>
  );
}
