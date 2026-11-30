import { useBlocker } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Modal } from '@/components/rbac/shared';
import { Button } from '@/components/ui/button';

export function NavigationGuard({ isDirty }: { isDirty: () => boolean }) {
  const { t } = useTranslation();
  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    currentLocation.pathname !== nextLocation.pathname && isDirty()
  );
  if (blocker.state !== 'blocked') return null;
  return (
    <Modal title={t('rbac.unsavedTitle')} description={t('rbac.unsavedDescription')} close={() => blocker.reset()}>
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="outline" onClick={() => blocker.reset()}>{t('rbac.keepEditing')}</Button>
        <Button variant="destructive" onClick={() => blocker.proceed()}>{t('rbac.discardChanges')}</Button>
      </div>
    </Modal>
  );
}
