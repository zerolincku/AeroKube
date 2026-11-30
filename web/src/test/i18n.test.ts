import i18n from '@/i18n';

describe('i18n', () => {
  it('switches language between en and zh-CN and syncs html lang', async () => {
    await i18n.changeLanguage('zh-CN');
    expect(i18n.t('rbac.overview')).toBe('权限概览');
    expect(document.documentElement.lang).toBe('zh-CN');

    await i18n.changeLanguage('en');
    expect(i18n.t('rbac.overview')).toBe('Access overview');
    expect(document.documentElement.lang).toBe('en');
  });
});
