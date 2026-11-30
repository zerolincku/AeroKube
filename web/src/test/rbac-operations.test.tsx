import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { vi } from 'vitest';
import { AssignmentDialog, ResetPasswordDialog } from '@/pages/rbac/ResourceDialogs';
import { apiClient } from '@/api/client';
import { rbac, type Entry } from '@/api/modules/rbac';
import { ApiRequestError, normalizeApiError } from '@/api/error';
import { AxiosError } from 'axios';
import { identity } from './rbac-fixtures';
import Account from '@/pages/rbac/Account';
import { useStore } from '@/store/useStore';

const role: Entry = {
  id: 'role-1',
  code: 'reader',
  name: 'Reader',
  description: '',
  enabled: true,
  builtin: false,
  version: 1,
  created_at: '',
  updated_at: '',
};
beforeEach(() => vi.restoreAllMocks());

it('preserves the profile edit version across background identity refreshes', async () => {
  useStore.setState({ identity });
  vi.spyOn(apiClient, 'get').mockResolvedValue([]);
  const profile = vi
    .spyOn(rbac, 'profile')
    .mockRejectedValue(new ApiRequestError({ message: 'Version conflict', status: 409 }));
  render(<Account />);
  fireEvent.change(screen.getByLabelText('Display name'), { target: { value: 'Local edit' } });
  act(() =>
    useStore.setState({
      identity: { ...identity, user: { ...identity.user, version: identity.user.version + 1 } },
    })
  );
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Version conflict');
  expect(profile).toHaveBeenCalledExactlyOnceWith(identity.user.version, 'Local edit');
});

it('keeps assignments on other pages and uses the fresh parent version', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue({ ...identity.user, version: 8 });
  vi.spyOn(rbac, 'bindings').mockResolvedValue([role]);
  vi.spyOn(apiClient, 'get').mockResolvedValue({
    items: [{ ...role, id: 'role-2', name: 'Writer' }],
    total: 40,
    page: 1,
    page_size: 20,
  });
  const bind = vi.spyOn(rbac, 'bind').mockResolvedValue({ updated: true });
  const saved = vi.fn();
  render(<AssignmentDialog kind="users" item={identity.user} close={vi.fn()} saved={saved} />);
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Writer · reader' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Search roles or permissions' }), {
    target: { value: 'unmatched' },
  });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(bind).toHaveBeenCalledWith('users', expect.objectContaining({ version: 8 }), [
      'role-1',
      'role-2',
    ])
  );
  expect(saved).toHaveBeenCalledOnce();
});

it('keeps the authorization dialog open after version conflicts without retrying', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [role], total: 1 });
  const bind = vi
    .spyOn(rbac, 'bind')
    .mockRejectedValue(new ApiRequestError({ message: 'Version conflict', status: 409 }));
  const saved = vi.fn();
  render(<AssignmentDialog kind="users" item={identity.user} close={vi.fn()} saved={saved} />);
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Version conflict');
  expect(bind).toHaveBeenCalledOnce();
  expect(saved).not.toHaveBeenCalled();
});

it('refuses to save empty assignments when loading bindings failed', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockRejectedValue(new Error('Bindings unavailable'));
  vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [], total: 0 });
  render(
    <AssignmentDialog kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  expect(await screen.findByRole('alert')).toHaveTextContent('Bindings unavailable');
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
});

it('requires matching passwords before resetting an account', async () => {
  const reset = vi.spyOn(rbac, 'resetPassword');
  render(<ResetPasswordDialog user={identity.user} close={vi.fn()} saved={vi.fn()} />);
  fireEvent.change(screen.getByLabelText('New password'), {
    target: { value: 'new-password-2026' },
  });
  fireEvent.change(screen.getByLabelText('Confirm password'), {
    target: { value: 'different-password' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Reset password' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The passwords do not match.');
  expect(reset).not.toHaveBeenCalled();
});

it('normalizes the Go error envelope and retains request identifiers', () => {
  const error = new AxiosError('Request failed', 'ERR_BAD_REQUEST', undefined, undefined, {
    data: { code: 'VERSION_CONFLICT', message: 'Resource changed', request_id: 'trace-1' },
    status: 409,
    statusText: 'Conflict',
    headers: {},
    config: { headers: {} },
  } as never);
  expect(normalizeApiError(error)).toMatchObject({
    message: 'Resource changed',
    code: 'VERSION_CONFLICT',
    status: 409,
    raw: { request_id: 'trace-1' },
  });
});
