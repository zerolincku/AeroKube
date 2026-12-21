import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { vi } from 'vitest';
import App from '@/App';
import { rbac, type Resource } from '@/api/modules/rbac';
import { apiClient } from '@/api/client';
import { setAccessToken } from '@/auth/session';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const config = vi.hoisted(() => ({ mode: 'hash', basename: '', loginPath: '/login' }));
vi.mock('@/config/router', async (original) => ({
  ...await original<typeof import('@/config/router')>(),
  ROUTER_CONFIG: config,
}));

afterEach(() => vi.restoreAllMocks());

describe.each(['hash', 'browser'])('%s edit navigation through the real App', (mode) => {
  it.each(['users', 'roles', 'permissions'])('keeps the shell when editing %s', async (kind) => {
    config.mode = mode;
    useStore.getState().handleUnauthorized();
    useStore.setState({ authReady: false });
    setAccessToken('navigation-test');
    const me = vi.spyOn(rbac, 'me').mockResolvedValue({
      ...identity,
      permissions: ['users', 'roles', 'permissions'].flatMap((resource) => [
        `rbac.${resource}.read`, `rbac.${resource}.write`,
      ]),
    });
    const record: Resource = kind === 'users' ? identity.user : {
      id: 'entry-1', code: 'reader', name: 'Reader', description: '',
      enabled: true, builtin: false, version: 1, created_at: '', updated_at: '',
    };
    const path = `/rbac/${kind}`;
    window.history.replaceState(null, '', mode === 'hash' ? `/#${path}` : path);
    let resolveDetail!: (record: Resource) => void;
    const detail = new Promise<Resource>((resolve) => { resolveDetail = resolve; });
    vi.spyOn(apiClient, 'get').mockImplementation(async (url) => {
      if (url === `${path}/${record.id}`) return detail;
      if (url === path) return { items: [record], total: 1 };
      if (url.endsWith('/login-state')) return { failures: 0, locked_until: null };
      return [];
    });
    vi.spyOn(rbac, 'get').mockResolvedValue(record);
    vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
    vi.spyOn(rbac, 'list').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
    render(<App />);
    const edit = await screen.findByRole('link', { name: 'Edit' }, { timeout: 10000 });
    const main = screen.getByRole('main');
    const header = screen.getByRole('button', { name: 'Open navigation menu' }).closest('header');
    const userMenuButton = screen.getByRole('button', { name: /^O Operator$/i });
    expect(fireEvent.click(edit)).toBe(false);
    expect(await within(main).findByRole('status')).toHaveTextContent('Loading');
    expect(header).toBeVisible();
    expect(userMenuButton).toBeVisible();
    expect(me).toHaveBeenCalledTimes(1);
    await act(async () => resolveDetail(record));
    expect(await screen.findByRole('heading', {
      name: kind === 'users' ? 'Operator' : 'Reader', level: 1,
    })).toBeInTheDocument();
    expect(header).toBeVisible();
    expect(screen.getByRole('main')).toBe(main);
    expect(me).toHaveBeenCalledTimes(1);
    const nameField = await screen.findByLabelText(kind === 'users' ? 'Display name' : 'Name');
    fireEvent.change(nameField, { target: { value: 'Unsaved change' } });
    fireEvent.click(userMenuButton);
    fireEvent.click(await screen.findByRole('button', { name: 'Account security' }));
    expect(await screen.findByRole('dialog')).toHaveTextContent('Unsaved changes');
    fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
    expect(nameField).toHaveValue('Unsaved change');
    expect(header).toBeVisible();
  }, 15000);
});
