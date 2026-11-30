import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { UNSAFE_DataRouterContext } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Modal } from '@/components/rbac/shared';
import { Button } from '@/components/ui/button';
import { NavigationGuard } from '@/components/rbac/NavigationGuard';

export function useUnsavedChanges(dirty: boolean) {
  const { t } = useTranslation();
  const [pending, setPending] = useState<(() => void) | null>(null);
  const router = useContext(UNSAFE_DataRouterContext);
  const dirtyRef = useRef(dirty);
  useEffect(() => { dirtyRef.current = dirty; }, [dirty]);
  const isDirty = useCallback(() => dirtyRef.current, []);
  useEffect(() => {
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (!dirtyRef.current) return;
      event.preventDefault();
      event.returnValue = '';
    };
    window.addEventListener('beforeunload', beforeUnload);
    return () => window.removeEventListener('beforeunload', beforeUnload);
  }, []);
  return {
    guard: <>
      {router && <NavigationGuard isDirty={isDirty} />}
      {pending && <Modal title={t('rbac.unsavedTitle')} description={t('rbac.reloadDiscards')} close={() => setPending(null)}>
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="outline" onClick={() => setPending(null)}>{t('rbac.keepEditing')}</Button>
          <Button variant="destructive" onClick={() => {
            setPending(null);
            pending();
          }}>{t('rbac.discardReload')}</Button>
        </div>
      </Modal>}
    </>,
    confirmReload: (reload: () => void) => {
      if (dirtyRef.current) setPending(() => reload);
      else reload();
    },
    allowNavigation: () => { dirtyRef.current = false; },
  };
}
