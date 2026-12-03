import { fireEvent, render as renderView, screen, waitFor } from '@testing-library/react';
import { HashRouter } from 'react-router-dom';
import type { ReactElement } from 'react';
import { vi } from 'vitest';
import Resources from '@/pages/rbac/Resources';
import { AssignmentDialog, DetailDialog } from '@/pages/rbac/ResourceDialogs';
import { ResourceActions } from '@/pages/rbac/ResourceActions';
import { apiClient } from '@/api/client';
import { rbac, type Entry } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';
import { AccountRoleEditor } from '@/pages/rbac/AccountRoleEditor';

const render = (element: ReactElement) => renderView(element, { wrapper: HashRouter });

const role: Entry = {
  id: 'role-1',
  code: 'reader',
  name: 'Reader',
  description: '',
  enabled: true,
  builtin: false,
  version: 2,
  created_at: '',
  updated_at: '',
};
beforeEach(() => {
  vi.restoreAllMocks();
  useStore.setState({
    identity: {
      ...identity,
      permissions: [
        'rbac.users.read',
        'rbac.users.write',
        'rbac.roles.read',
        'rbac.roles.write',
        'rbac.permissions.read',
      ],
    },
  });
  vi.spyOn(useStore.getState(), 'syncAuthFromStorage').mockResolvedValue(undefined);
});

it('uses shared selects for status and page size and resets pagination on filtering', async () => {
  const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [], total: 120 });
  render(<Resources kind="roles" />);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Go to next page' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }));
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/roles', expect.objectContaining({ params: expect.objectContaining({ page: 2 }) })));
  fireEvent.keyDown(screen.getByRole('combobox', { name: 'Status' }), { key: 'ArrowDown' });
  fireEvent.keyDown(await screen.findByRole('option', { name: 'Disabled' }), { key: 'Enter' });
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/roles', expect.objectContaining({ params: expect.objectContaining({ enabled: 'false', page: 1 }) })));
  fireEvent.keyDown(screen.getByRole('combobox', { name: 'Page size' }), { key: 'ArrowDown' });
  fireEvent.keyDown(await screen.findByRole('option', { name: '50 / page' }), { key: 'Enter' });
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/roles', expect.objectContaining({ params: expect.objectContaining({ enabled: 'false', page: 1, page_size: 50 }) })));
  fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
  expect(screen.getByRole('combobox', { name: 'Status' })).toHaveTextContent('All statuses');
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/roles', expect.objectContaining({ params: { search: '', page: 1, page_size: 50 } })));
});

it('opens editing and binding from detail using the current server version', async () => {
  const latest = { ...identity.user, version: 8 };
  vi.spyOn(apiClient, 'get').mockImplementation(async (url) =>
    url === '/rbac/users/user-1'
      ? latest
      : url.endsWith('/login-state')
      ? { failures: 0, locked_until: null }
      : []
  );
  const action = vi.fn();
  render(<DetailDialog kind="users" item={identity.user} close={vi.fn()} onAction={action} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
  expect(action).toHaveBeenLastCalledWith('edit', latest);
  fireEvent.click(screen.getByRole('button', { name: 'Assign roles' }));
  expect(action).toHaveBeenLastCalledWith('assign', latest);
});

it('explains the protected system role instead of silently hiding its actions', () => {
  render(
    <ResourceActions
      kind="roles"
      item={{ ...role, code: 'superadmin', builtin: true }}
      onAction={vi.fn()}
    />
  );
  expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Assign permissions' })).toBeDisabled();
  expect(screen.getByText(/automatically has all permissions/)).toBeInTheDocument();
});

it('requires explicit confirmation before clearing every existing assignment', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([role]);
  vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [role], total: 1 });
  const bind = vi.spyOn(rbac, 'bind').mockResolvedValue({ updated: true });
  render(
    <AssignmentDialog kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  fireEvent.click(screen.getByRole('checkbox', { name: /I understand/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(bind).toHaveBeenCalledWith('users', identity.user, []));
});

it('retains newly selected labels when searching another page', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(apiClient, 'get')
    .mockResolvedValueOnce({ items: [role], total: 40 })
    .mockResolvedValue({ items: [], total: 40 });
  render(
    <AssignmentDialog kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Search roles or permissions' }), {
    target: { value: 'unmatched' },
  });
  expect(
    await screen.findByRole('button', { name: 'Remove Reader from selection' })
  ).toBeInTheDocument();
});

it('filters users by selecting a named role instead of entering an ID', async () => {
  const get = vi.spyOn(apiClient, 'get').mockImplementation(async (url) => ({
    items: url === '/rbac/roles' ? [role] : [identity.user],
    total: 1,
  }));
  render(<Resources kind="users" />);
  fireEvent.click(screen.getByRole('button', { name: 'Choose a role to filter' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Reader · reader' }));
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/rbac/users',
      expect.objectContaining({ params: expect.objectContaining({ role_id: role.id }) })
    )
  );
});

it('creates role details and selected permissions in one request', async () => {
  const permission = {
    ...role,
    id: 'permission-1',
    code: 'rbac.users.read',
    name: 'Read users',
  };
  vi.spyOn(apiClient, 'get').mockImplementation(async (url) => ({
    items: url === '/rbac/permissions' ? [permission] : [],
    total: url === '/rbac/permissions' ? 1 : 0,
  }));
  const create = vi.spyOn(rbac, 'create').mockResolvedValue(role);
  const bind = vi.spyOn(rbac, 'bind');
  render(<AccountRoleEditor kind="roles" close={vi.fn()} saved={vi.fn()} />);
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: 'reader' } });
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Reader' } });
  fireEvent.click(
    await screen.findByRole('checkbox', { name: 'Read users · rbac.users.read' })
  );
  fireEvent.click(screen.getByRole('button', { name: 'Save details and authorization' }));
  await waitFor(() =>
    expect(create).toHaveBeenCalledWith(
      'roles',
      expect.objectContaining({
        code: 'reader',
        name: 'Reader',
        permission_ids: ['permission-1'],
      })
    )
  );
  expect(bind).not.toHaveBeenCalled();
});

it('links role details to the dedicated member management page', async () => {
  vi.spyOn(apiClient, 'get').mockImplementation(async (url) =>
    url === '/rbac/roles/role-1'
      ? role
      : url.endsWith('/users')
      ? { items: [identity.user], total: 1 }
      : url === '/rbac/roles'
      ? { items: [role], total: 1 }
      : []
  );
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([role]);
  render(<DetailDialog kind="roles" item={role} close={vi.fn()} onAction={vi.fn()} />);
  const links = await screen.findAllByRole('link', { name: 'Assign users' });
  expect(
    links.every((link) => link.getAttribute('href') === '#/rbac/roles/role-1/members')
  ).toBe(true);
});
