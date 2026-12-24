import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { vi } from 'vitest';
import App from '@/App';
import { useStore } from '@/store/useStore';
import { rbac } from '@/api/modules/rbac';
import * as authApi from '@/api/modules/auth';
import { ApiRequestError } from '@/api/error';
import { apiClient } from '@/api/client';
import { setAccessToken } from '@/auth/session';
import { identity } from './rbac-fixtures';

beforeEach(() => {
  vi.restoreAllMocks();
  useStore.getState().handleUnauthorized();
  useStore.setState({ authReady: false });
});
describe('RBAC route guards', () => {
  it('requires login and does not prefill credentials', async () => {
    window.location.hash = '#/rbac/users';
    render(<App />);
    expect(await screen.findByLabelText('Username')).toHaveValue('');
    expect(screen.getByLabelText('Password')).toHaveValue('');
  });
  it('toggles password visibility and renders inline error states on login failure', async () => {
    const user = userEvent.setup();
    vi.spyOn(authApi, 'loginWithPassword')
      .mockRejectedValueOnce(new ApiRequestError({ message: 'Invalid credentials', status: 401 }))
      .mockRejectedValueOnce(new ApiRequestError({ message: 'Too many attempts', status: 429 }));

    window.location.hash = '#/login';
    render(<App />);

    const usernameInput = await screen.findByLabelText('Username');
    const passwordInput = screen.getByLabelText('Password');
    expect(passwordInput).toHaveAttribute('type', 'password');

    await user.click(screen.getByRole('button', { name: 'Show password' }));
    expect(passwordInput).toHaveAttribute('type', 'text');
    await user.click(screen.getByRole('button', { name: 'Hide password' }));
    expect(passwordInput).toHaveAttribute('type', 'password');

    await user.type(usernameInput, 'admin');
    await user.type(passwordInput, 'wrong-password');
    await user.click(screen.getByRole('button', { name: 'Sign in' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('Sign in failed');
    expect(screen.getByRole('alert')).toHaveTextContent('Invalid credentials');

    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Account temporarily locked');
    expect(screen.getByRole('alert')).toHaveTextContent('Too many attempts');

    await user.type(passwordInput, '1');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
  it('rejects direct navigation without the required permission', async () => {
    setAccessToken('opaque-token');
    vi.spyOn(rbac, 'me').mockResolvedValue(identity);
    window.location.hash = '#/rbac/roles';
    render(<App />);
    expect(
      await screen.findByRole('heading', { name: /403/ }, { timeout: 5000 })
    ).toBeInTheDocument();
  });
  it('forces password change before opening management pages', async () => {
    setAccessToken('opaque-token');
    vi.spyOn(rbac, 'me').mockResolvedValue({
      ...identity,
      user: { ...identity.user, must_change_password: true },
    });
    window.location.hash = '#/rbac/users';
    render(<App />);
    expect(
      await screen.findByText(
        'Change your initial or reset password before accessing management features.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Users' })).not.toBeInTheDocument();
  });
  it('renders real user rows and hides write actions for a reader', async () => {
    setAccessToken('opaque-token');
    vi.spyOn(rbac, 'me').mockResolvedValue(identity);
    vi.spyOn(apiClient, 'get').mockResolvedValue({
      items: [identity.user],
      total: 1,
      page: 1,
      page_size: 20,
    });
    window.location.hash = '#/rbac/users';
    render(<App />);
    expect(await screen.findByRole('link', { name: 'Operator' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Create' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument();
  });
});
