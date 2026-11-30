import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rbac, type Entry, type Resource } from '@/api/modules/rbac';
import { Button } from '@/components/ui/button';
import { Check, Empty, ErrorNotice, Modal } from '@/components/rbac/shared';
import { BindingSelector } from './BindingSelector';

export function AssignmentDialog({
  kind,
  item,
  close,
  saved,
}: {
  kind: 'users' | 'roles';
  item: Resource;
  close: () => void;
  saved: () => void;
}) {
  const { t } = useTranslation();
  const [parent, setParent] = useState<Resource>();
  const [original, setOriginal] = useState<Entry[]>([]);
  const [selected, setSelected] = useState<Entry[]>([]);
  const [ready, setReady] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let active = true;
    async function load() {
      try {
        const record = await rbac.get(kind, item.id);
        const bindings = await rbac.bindings(kind, item.id);
        if (active) {
          setParent(record);
          setOriginal(bindings);
          setSelected(bindings);
          setConfirmed(false);
          setError(undefined);
        }
      } catch (reason) {
        if (active) setError(reason);
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, [kind, item.id, revision]);
  const added = selected.filter(
    (entry) => !original.some((current) => current.id === entry.id)
  ).length;
  const removed = original.filter(
    (entry) => !selected.some((current) => current.id === entry.id)
  ).length;
  const clearing = original.length > 0 && !selected.length;
  return (
    <Modal
      title={t(kind === 'users' ? 'rbac.assignRoles' : 'rbac.assignPermissions')}
      description={`${'username' in item ? item.username : item.name} · ${t(
        'rbac.assignmentHint'
      )}`}
      close={close}
      busy={busy}
      wide
    >
      <ErrorNotice
        error={error}
        retry={() => {
          setParent(undefined);
          setRevision((value) => value + 1);
        }}
      />
      {!parent && !error && <Empty loading />}
      {parent && (
        <>
          <BindingSelector
            kind={kind === 'users' ? 'roles' : 'permissions'}
            selected={selected}
            onChange={setSelected}
            onReady={setReady}
            disabled={busy}
          />
          <p className="text-sm text-muted-foreground">
            {t('rbac.bindingChanges', { added, removed })}
          </p>
          {clearing && (
            <Check
              checked={confirmed}
              onChange={setConfirmed}
              disabled={busy}
              label={t('rbac.confirmClearBindings')}
            />
          )}
          <div className="sticky -bottom-4 z-10 flex justify-end gap-2 border-t bg-background py-4">
            <Button variant="outline" onClick={close} disabled={busy}>
              {t('rbac.cancel')}
            </Button>
            <Button
              disabled={
                !ready || busy || !!error || (!added && !removed) || (clearing && !confirmed)
              }
              onClick={async () => {
                setBusy(true);
                try {
                  await rbac.bind(
                    kind,
                    parent,
                    selected.map((entry) => entry.id)
                  );
                  saved();
                } catch (reason) {
                  setError(reason);
                } finally {
                  setBusy(false);
                }
              }}
            >
              {t('rbac.save')}
            </Button>
          </div>
        </>
      )}
    </Modal>
  );
}
