import { useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { can, rbac, type Entry, type Resource } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { Check, Empty, ErrorNotice, Field } from '@/components/rbac/shared';
import { EditorSurface } from '@/components/rbac/EditorSurface';
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs';
import { BindingSelector } from './BindingSelector';
import { useUnsavedChanges } from '@/hooks/use-unsaved-changes';

export function AccountRoleEditor({
  kind,
  item,
  close,
  saved,
  inline = false,
  initialTab = 'details',
  security,
  onTabChange,
}: {
  kind: 'users' | 'roles';
  item?: Resource;
  close: () => void;
  saved: () => void;
  inline?: boolean;
  initialTab?: string;
  security?: ReactNode;
  onTabChange?: (tab: string) => void;
}) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const catalog = kind === 'users' ? 'roles' : 'permissions';
  const assignable = can(identity, `rbac.${catalog}.read`);
  const [record, setRecord] = useState<Resource | undefined>(item);
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [password, setPassword] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const [required, setRequired] = useState(true);
  const [selected, setSelected] = useState<Entry[]>([]);
  const [original, setOriginal] = useState<Entry[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [catalogReady, setCatalogReady] = useState(!assignable);
  const [loading, setLoading] = useState(!!item);
  const [loadFailed, setLoadFailed] = useState(false);
  const [revision, setRevision] = useState(0);
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState(initialTab);
  const dirty = !loading && !loadFailed && (
    name !== (record ? 'username' in record ? record.display_name : record.name : '') ||
    description !== (record && 'description' in record ? record.description : '') ||
    enabled !== (record?.enabled ?? true) ||
    (!record && (!!code || !!password || !!confirmation || !required)) ||
    selected.length !== original.length || selected.some((entry) => !original.some((initial) => initial.id === entry.id))
  );
  const { guard, allowNavigation, confirmReload } = useUnsavedChanges(inline && dirty);
  useEffect(() => {
    if (!item) return;
    let active = true;
    async function load() {
      setLoading(true);
      setLoadFailed(false);
      setError(undefined);
      try {
        const latest = await rbac.get(kind, item!.id);
        const bindings = assignable ? await rbac.bindings(kind, item!.id) : [];
        if (!active) return;
        setRecord(latest);
        setCode('username' in latest ? latest.username : latest.code);
        setName('username' in latest ? latest.display_name : latest.name);
        setDescription('description' in latest ? latest.description : '');
        setEnabled(latest.enabled);
        setSelected(bindings);
        setOriginal(bindings);
        setConfirmed(false);
        setLoading(false);
      } catch (reason) {
        if (active) {
          setError(reason);
          setLoadFailed(true);
          setLoading(false);
        }
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, [item, kind, assignable, revision]);
  const clearing = original.length > 0 && selected.length === 0;
  const saveBlocked = loading || loadFailed || (assignable && !catalogReady) || (clearing && !confirmed) || busy;
  return (
    <EditorSurface
      inline={inline}
      title={t(item ? 'rbac.editResource' : 'rbac.createResource', {
        resource: t(`rbac.${kind}`),
      })}
      description={t(kind === 'users' ? 'rbac.userFormHint' : 'rbac.roleFormHint')}
      close={close}
      busy={busy}
      wide
    >
      {guard}
      <Tabs
        value={tab}
        onValueChange={(value) => {
          setTab(value);
          onTabChange?.(value);
        }}
        className="gap-0"
      >
        {inline && (
          <div className="mb-4 border-b">
            <TabsList variant="line" className="h-12 max-w-full gap-3 sm:gap-5">
              <TabsTrigger value="details">{t('rbac.basicInfo')}</TabsTrigger>
              <TabsTrigger value="access">
                {t(kind === 'users' ? 'rbac.roleSelection' : 'rbac.permissionTree')}
              </TabsTrigger>
              {security && <TabsTrigger value="security">{t('rbac.account')}</TabsTrigger>}
            </TabsList>
          </div>
        )}
        <ErrorNotice
          error={error}
          retry={item && !busy ? () => confirmReload(() => setRevision((value) => value + 1)) : undefined}
        />
        {loading ? (
          <Empty loading />
        ) : (
          <form
            className={inline && tab === 'security' ? 'hidden' : 'space-y-5'}
            onInvalidCapture={() => setTab('details')}
            onSubmit={async (event) => {
              event.preventDefault();
              if (saveBlocked) return;
              if (kind === 'users' && !item && password !== confirmation) {
                setError(new Error(t('rbac.passwordMismatch')));
                return;
              }
              setBusy(true);
              setError(undefined);
              try {
                const values = {
                  ...(kind === 'users' ? { display_name: name } : { name, description }),
                  enabled,
                  ...(assignable
                    ? {
                        [kind === 'users' ? 'role_ids' : 'permission_ids']: selected.map(
                          (entry) => entry.id
                        ),
                      }
                    : {}),
                };
                if (record)
                  await rbac.patch(kind, record.id, { ...values, version: record.version });
                else
                  await rbac.create(kind, {
                    ...values,
                    ...(kind === 'users'
                      ? { username: code, password, must_change_password: required }
                      : { code }),
                  });
                allowNavigation();
                saved();
              } catch (reason) {
                setError(reason);
              } finally {
                setBusy(false);
              }
            }}
          >
            <fieldset disabled={busy || loadFailed} className="space-y-5">
              <TabsContent
                value="details"
                forceMount
                hidden={inline && tab !== 'details'}
                className={inline ? 'grid gap-4' : ''}
              >
                {inline && (
                  <div>
                    <h2 className="font-semibold">{t('rbac.basicInfo')}</h2>
                    <p className="mt-2 text-sm leading-6 text-muted-foreground">
                      {t(kind === 'users' ? 'rbac.userDetailsHint' : 'rbac.roleDetailsHint')}
                    </p>
                  </div>
                )}
                <div className="space-y-5">
                  <div className="grid gap-5 sm:grid-cols-2">
                    <Field
                      name="resource-code"
                      label={t(kind === 'users' ? 'rbac.username' : 'rbac.code')}
                      value={code}
                      onChange={(event) => setCode(event.target.value)}
                      disabled={!!item}
                      required
                      maxLength={64}
                    />
                    <Field
                      name="resource-name"
                      label={t(kind === 'users' ? 'rbac.displayName' : 'rbac.name')}
                      value={name}
                      onChange={(event) => setName(event.target.value)}
                      required={kind === 'roles'}
                      maxLength={128}
                    />
                    {kind === 'roles' && (
                      <Field
                        name="resource-description"
                        label={t('rbac.description')}
                        value={description}
                        onChange={(event) => setDescription(event.target.value)}
                        maxLength={1024}
                      />
                    )}
                    {kind === 'users' && !item && (
                      <>
                        <Field
                          name="initial-password"
                          label={t('rbac.initialPassword')}
                          type="password"
                          autoComplete="new-password"
                          value={password}
                          onChange={(event) => setPassword(event.target.value)}
                          required
                          minLength={12}
                          maxLength={72}
                        />
                        <Field
                          name="confirm-initial-password"
                          label={t('rbac.confirmPassword')}
                          type="password"
                          autoComplete="new-password"
                          value={confirmation}
                          onChange={(event) => setConfirmation(event.target.value)}
                          required
                        />
                      </>
                    )}
                  </div>
                  {kind === 'users' && !item && (
                    <p className="text-sm text-muted-foreground">{t('rbac.passwordHint')}</p>
                  )}
                  <div className="flex flex-wrap gap-x-6">
                    <Check label={t('rbac.enabled')} checked={enabled} onChange={setEnabled} />
                    {kind === 'users' && !item && (
                      <Check
                        label={t('rbac.forcePassword')}
                        checked={required}
                        onChange={setRequired}
                      />
                    )}
                  </div>
                  {record?.enabled && !enabled && (
                    <p className="text-sm text-amber-700">{t(`rbac.disable${kind}`)}</p>
                  )}
                </div>
              </TabsContent>
              <TabsContent value="access" forceMount hidden={inline && tab !== 'access'}>
                {assignable ? (
                  <BindingSelector
                    kind={catalog}
                    selected={selected}
                    onChange={setSelected}
                    onReady={setCatalogReady}
                    disabled={busy}
                    unbounded={inline}
                  />
                ) : (
                  <p className="rounded-lg bg-muted p-3 text-sm">
                    {t('rbac.assignmentPreserved')}
                  </p>
                )}
                {clearing && (
                  <Check
                    checked={confirmed}
                    onChange={setConfirmed}
                    label={t('rbac.confirmClearBindings')}
                  />
                )}
              </TabsContent>
              {inline && tab !== 'access' && ((assignable && !catalogReady) || (clearing && !confirmed)) && (
                <div role="status" className="rounded-md border p-3 text-sm">
                  <p>{t(clearing && !confirmed ? 'rbac.confirmClearBindings' : 'rbac.catalogNotReady')}</p>
                  <Button type="button" variant="outline" size="sm" className="mt-2" onClick={() => {
                    setTab('access');
                    onTabChange?.('access');
                  }}>{t('rbac.reviewAccess')}</Button>
                </div>
              )}
              <div className="sticky -bottom-4 z-10 flex flex-wrap items-center justify-end gap-3 border-t bg-card py-3">
                {inline && (
                  <span className="mr-auto text-xs text-muted-foreground">
                    {t('rbac.saveTogether')}
                  </span>
                )}
                <Button variant="outline" type="button" onClick={close}>
                  {t('rbac.cancel')}
                </Button>
                <Button
                  type="submit"
                  disabled={saveBlocked}
                >
                  {t(busy ? 'rbac.saving' : 'rbac.saveAll')}
                </Button>
              </div>
            </fieldset>
          </form>
        )}
        {inline && security && <TabsContent value="security">{security}</TabsContent>}
      </Tabs>
    </EditorSurface>
  );
}
