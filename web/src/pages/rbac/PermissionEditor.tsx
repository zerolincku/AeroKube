import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rbac, type Entry } from '@/api/modules/rbac';
import { Button } from '@/components/ui/button';
import { Check, ErrorNotice, Field } from '@/components/rbac/shared';
import { EditorSurface } from '@/components/rbac/EditorSurface';
import { useUnsavedChanges } from '@/hooks/use-unsaved-changes';

export function PermissionEditor({
  item,
  close,
  saved,
  inline = false,
}: {
  item?: Entry;
  close: () => void;
  saved: () => void;
  inline?: boolean;
}) {
  const { t } = useTranslation();
  const [code, setCode] = useState(item?.code || '');
  const [name, setName] = useState(item?.name || '');
  const [description, setDescription] = useState(item?.description || '');
  const [enabled, setEnabled] = useState(item?.enabled ?? true);
  const [version, setVersion] = useState(item?.version || 0);
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [baseline, setBaseline] = useState(item);
  const { guard, allowNavigation, confirmReload } = useUnsavedChanges(inline && (
    code !== (baseline?.code || '') || name !== (baseline?.name || '') ||
    description !== (baseline?.description || '') || enabled !== (baseline?.enabled ?? true)
  ));
  return (
    <EditorSurface
      inline={inline}
      title={t(item ? 'rbac.edit' : 'rbac.create')}
      description={t('rbac.permissionDefinitionHint')}
      close={close}
      busy={busy}
    >
      {guard}
      <ErrorNotice
        error={error}
        retry={
          item && !busy
            ? () => confirmReload(() => {
                setBusy(true);
                void rbac
                  .get<Entry>('permissions', item.id)
                  .then((current) => {
                    setBaseline(current);
                    setName(current.name);
                    setDescription(current.description);
                    setEnabled(current.enabled);
                    setVersion(current.version);
                    setError(undefined);
                  })
                  .catch(setError)
                  .finally(() => setBusy(false));
              })
            : undefined
        }
      />
      <form
        className="w-full space-y-4"
        onSubmit={async (event) => {
          event.preventDefault();
          if (busy) return;
          setBusy(true);
          setError(undefined);
          try {
            if (item)
              await rbac.patch('permissions', item.id, { name, description, enabled, version });
            else await rbac.create('permissions', { code, name, description, enabled });
            allowNavigation();
            saved();
          } catch (reason) {
            setError(reason);
          } finally {
            setBusy(false);
          }
        }}
      >
        <fieldset disabled={busy} className="space-y-4">
          <Field
            name="permission-code"
            label={t('rbac.code')}
            value={code}
            onChange={(event) => setCode(event.target.value)}
            disabled={!!item}
            required
            maxLength={64}
            placeholder="orders.read"
          />
          <Field
            name="permission-name"
            label={t('rbac.name')}
            value={name}
            onChange={(event) => setName(event.target.value)}
            required
            maxLength={128}
          />
          <Field
            name="permission-description"
            label={t('rbac.description')}
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            maxLength={1024}
          />
          <Check label={t('rbac.enabled')} checked={enabled} onChange={setEnabled} />
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={close}>
              {t('rbac.cancel')}
            </Button>
            <Button type="submit">{t(busy ? 'rbac.saving' : 'rbac.save')}</Button>
          </div>
        </fieldset>
      </form>
    </EditorSurface>
  );
}
