import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useShallow } from 'zustand/react/shallow';
import { AlertCircle, ArrowRight, Eye, EyeOff, Globe, LockKeyhole, Moon, Sun } from 'lucide-react';
import { useStore } from '../store/useStore';
import { Button } from '../components/ui/button';
import { Input } from '../components/ui/input';
import { Label } from '../components/ui/label';
import { Card } from '../components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger } from '../components/ui/select';
import { BrandMark } from '../components/BrandMark';
import { ROUTE_PATHS } from '@/config/paths';
import { loginWithPassword } from '@/api/modules/auth';
import { ApiRequestError } from '@/api/error';
import { cn } from '@/lib/utils';

interface LoginErrorState {
  message: string;
  locked: boolean;
  credentialError: boolean;
}

export default function Login() {
  const navigate = useNavigate();
  const { setSession, addToast, theme, setTheme } = useStore(
    useShallow((s) => ({
      setSession: s.setSession,
      addToast: s.addToast,
      theme: s.theme,
      setTheme: s.setTheme,
    })),
  );
  const { t, i18n } = useTranslation();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [capsLockOn, setCapsLockOn] = useState(false);
  const [loading, setLoading] = useState(false);
  const [authError, setAuthError] = useState<LoginErrorState | null>(null);

  const languageValue = i18n.resolvedLanguage === 'zh-CN' ? 'zh-CN' : 'en';
  const resolvedDark =
    theme === 'dark'
    || (theme === 'system'
      && typeof window !== 'undefined'
      && window.matchMedia?.('(prefers-color-scheme: dark)').matches);

  const toggleLightDark = () => {
    setTheme(resolvedDark ? 'light' : 'dark');
  };

  const handlePasswordKeyEvent = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (typeof e.getModifierState === 'function') {
      setCapsLockOn(e.getModifierState('CapsLock'));
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedUsername = username.trim();
    if (!trimmedUsername || !password) {
      setAuthError({ message: t('login.errorDescription'), locked: false, credentialError: true });
      return;
    }

    setLoading(true);
    setAuthError(null);
    try {
      const session = await loginWithPassword({ username: trimmedUsername, password });
      setSession(session);
      addToast({ title: t('login.successTitle'), description: t('login.successDescription'), variant: 'success' });
      navigate(session.identity.user.must_change_password ? '/account' : ROUTE_PATHS.DASHBOARD);
    } catch (error) {
      console.error('Login failed:', error);
      const status =
        error instanceof ApiRequestError
          ? error.status
          : typeof error === 'object' && error !== null && 'status' in error
            ? (error as { status?: number }).status
            : undefined;
      const locked = status === 429;
      const credentialError = status === 400 || status === 401 || status === 403 || locked;
      const message = error instanceof Error && error.message ? error.message : t('login.errorDescription');
      setAuthError({ message, locked, credentialError });
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="relative flex min-h-dvh flex-col bg-[hsl(var(--ui-canvas))] text-foreground">
      <div
        aria-hidden="true"
        className="ak-hero-grid pointer-events-none absolute inset-x-0 top-0 h-[360px]"
      />

      <header className="relative z-10 flex h-[52px] w-full shrink-0 items-center justify-between border-b border-border/65 bg-[hsl(var(--ui-topbar)/0.95)] px-4 backdrop-blur-md sm:px-5">
        <div className="flex items-center gap-2">
          <BrandMark size="sm" />
          <span className="whitespace-nowrap text-[15px] font-semibold tracking-tight">{t('app.brand')}</span>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={toggleLightDark}
            aria-label={t('topNav.toggleTheme')}
            title={t('topNav.toggleTheme')}
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-transparent text-muted-foreground transition-colors hover:border-border/70 hover:bg-accent hover:text-foreground"
          >
            {resolvedDark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>

          <div className="w-8">
            <Select
              value={languageValue}
              onValueChange={(v) => {
                void i18n.changeLanguage(v as 'en' | 'zh-CN');
              }}
            >
              <SelectTrigger
                className="h-8 w-8 justify-center border-0 bg-transparent px-0 shadow-none ring-0 hover:bg-accent focus:ring-0 focus:ring-offset-0 [&>svg:last-child]:hidden"
                aria-label={t('settings.preferences.language')}
                title={t('settings.preferences.language')}
              >
                <Globe className="h-4 w-4 text-muted-foreground" />
              </SelectTrigger>
              <SelectContent side="bottom" align="end" className="w-32 min-w-32">
                <SelectItem value="en">{t('common.language.english')}</SelectItem>
                <SelectItem value="zh-CN">{t('common.language.chineseSimplified')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </header>

      <main className="relative z-10 flex flex-1 items-center justify-center px-4 py-10 sm:px-6">
        <Card className="w-full max-w-[400px] overflow-hidden">
          <div className="border-b border-border/80 bg-muted/25 px-6 pt-6 pb-5">
            <div className="mb-4 inline-flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-card shadow-[0_1px_2px_rgb(15_23_42/0.03)]">
              <BrandMark size="sm" />
            </div>
            <h1 className="text-xl font-semibold tracking-tight text-foreground">{t('login.title')}</h1>
            <p className="mt-1 text-xs text-muted-foreground">{t('login.description')}</p>
          </div>

          <form onSubmit={handleSubmit} className="space-y-4 p-6">
            {authError && (
              <div
                role="alert"
                className={cn(
                  'flex items-start gap-2.5 rounded-lg border px-3 py-2.5 text-xs',
                  authError.locked
                    ? 'border-status-warning-border bg-status-warning-subtle text-status-warning'
                    : 'border-status-danger-border bg-status-danger-subtle text-status-danger',
                )}
              >
                {authError.locked ? (
                  <LockKeyhole className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                ) : (
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                )}
                <div className="min-w-0 space-y-0.5">
                  <div className="font-semibold">
                    {authError.locked ? t('login.lockedTitle') : t('login.errorTitle')}
                  </div>
                  <div className="break-words leading-relaxed opacity-90">{authError.message}</div>
                </div>
              </div>
            )}

            <div className="space-y-1.5">
              <Label htmlFor="username" className="text-xs">
                {t('login.username')}
              </Label>
              <Input
                id="username"
                name="username"
                type="text"
                autoComplete="username"
                autoFocus
                placeholder={t('login.usernamePlaceholder')}
                value={username}
                onChange={(e) => {
                  setUsername(e.target.value);
                  if (authError) setAuthError(null);
                }}
                aria-invalid={Boolean(authError?.credentialError)}
                className="h-10"
                required
              />
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="password" className="text-xs">
                  {t('login.password')}
                </Label>
                {capsLockOn && (
                  <span className="rounded border border-status-warning-border bg-status-warning-subtle px-1.5 py-0.5 font-mono text-[11px] leading-none text-status-warning">
                    {t('login.capsLock')}
                  </span>
                )}
              </div>
              <div className="relative">
                <Input
                  id="password"
                  name="password"
                  type={showPassword ? 'text' : 'password'}
                  autoComplete="current-password"
                  placeholder={t('login.passwordPlaceholder')}
                  value={password}
                  onChange={(e) => {
                    setPassword(e.target.value);
                    if (authError) setAuthError(null);
                  }}
                  onKeyUp={handlePasswordKeyEvent}
                  onKeyDown={handlePasswordKeyEvent}
                  aria-invalid={Boolean(authError?.credentialError)}
                  className="h-10 pr-10"
                  required
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((prev) => !prev)}
                  aria-label={showPassword ? t('login.hidePassword') : t('login.showPassword')}
                  aria-pressed={showPassword}
                  className="absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-r-md text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                </button>
              </div>
            </div>

            <div className="pt-1">
              <Button className="w-full" size="lg" type="submit" loading={loading}>
                <span>{loading ? t('common.actions.signingIn') : t('common.actions.signIn')}</span>
                {!loading && <ArrowRight className="h-4 w-4 opacity-80" aria-hidden="true" />}
              </Button>
            </div>
          </form>
        </Card>
      </main>
    </div>
  );
}
