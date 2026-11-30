import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { HashRouter, MemoryRouter, Routes, Route } from 'react-router-dom';
import { vi } from 'vitest';
import ResourceWorkspace from '@/pages/rbac/ResourceWorkspace';
import Resources from '@/pages/rbac/Resources';
import { AccountRoleEditor } from '@/pages/rbac/AccountRoleEditor';
import { apiClient } from '@/api/client';
import { rbac, type Entry } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const role: Entry = {
  id: 'role-1',
  code: 'reader',
  name: 'Reader',
  description: '',
  enabled: true,
  builtin: false,
  version: 4,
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

it('uses addressable details and authorization links instead of row dialog buttons', async () => {
  vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [role], total: 1 });
  render(<Resources kind="roles" />, { wrapper: HashRouter });
  expect(await screen.findByRole('link', { name: 'Reader' })).toHaveAttribute(
    'href',
    '#/rbac/roles/role-1'
  );
  expect(screen.getByRole('link', { name: 'Assign permissions' })).toHaveAttribute(
    'href',
    '#/rbac/roles/role-1?tab=access'
  );
  expect(screen.getByRole('link', { name: 'Create' })).toHaveAttribute(
    'href',
    '#/rbac/roles/new'
  );
  expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'More actions for Reader' })).toBeInTheDocument();
});

it('keeps edits across tabs and saves profile and roles in one request', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(rbac, 'list').mockResolvedValue({
    items: [role],
    total: 1,
    page: 1,
    page_size: 100,
  });
  const patch = vi.spyOn(rbac, 'patch').mockResolvedValue(identity.user);
  render(
    <AccountRoleEditor
      inline
      kind="users"
      item={identity.user}
      close={vi.fn()}
      saved={vi.fn()}
    />
  );
  fireEvent.change(await screen.findByLabelText('Display name'), {
    target: { value: 'Tab edit' },
  });
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Assigned roles' }), {
    button: 0,
    ctrlKey: false,
  });
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  expect(patch).not.toHaveBeenCalled();
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Details' }), {
    button: 0,
    ctrlKey: false,
  });
  expect(screen.getByLabelText('Display name')).toHaveValue('Tab edit');
  fireEvent.click(screen.getByRole('button', { name: 'Save details and authorization' }));
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      'users',
      identity.user.id,
      expect.objectContaining({
        display_name: 'Tab edit',
        role_ids: ['role-1'],
        version: identity.user.version,
      })
    )
  );
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('opens a direct authorization URL in the correct tab', async () => {
  vi.spyOn(apiClient, 'get').mockResolvedValue(role);
  vi.spyOn(rbac, 'get').mockResolvedValue(role);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(rbac, 'list').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
  render(
    <MemoryRouter initialEntries={['/rbac/roles/role-1?tab=access']}>
      <Routes>
        <Route path="/rbac/roles/:resourceId" element={<ResourceWorkspace kind="roles" />} />
      </Routes>
    </MemoryRouter>
  );
  expect(await screen.findByRole('tab', { name: 'Permissions' })).toHaveAttribute(
    'data-state',
    'active'
  );
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Assign users' })).toHaveAttribute(
    'href',
    '/rbac/roles/role-1/members'
  );
});
