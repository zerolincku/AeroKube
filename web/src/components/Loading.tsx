import { useTranslation } from 'react-i18next';

export default function Loading({ scope = 'screen' }: { scope?: 'screen' | 'content' }) {
    const { t } = useTranslation();

    return (
        <div
            role="status"
            className={`flex items-center justify-center ${scope === 'content' ? 'flex-1 py-8' : 'min-h-screen'}`}
        >
            <div className="flex flex-col items-center gap-4">
                <div aria-hidden="true" className="w-12 h-12 border-4 border-primary border-t-transparent rounded-full animate-spin motion-reduce:animate-none" />
                <p className="text-muted-foreground">{t('loading.message')}</p>
            </div>
        </div>
    );
}
