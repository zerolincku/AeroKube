import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { vi } from 'vitest';
import { AccountRoleEditor } from '@/pages/rbac/AccountRoleEditor';
import RoleMembersPage from '@/pages/rbac/RoleMembersPage';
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
  version: 7,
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
        'rbac.permissions.read',
      ],
    },
  });
  vi.spyOn(useStore.getState(), 'syncAuthFromStorage').mockResolvedValue(undefined);
});

it('edits account fields and roles atomically using the refreshed version', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue({ ...identity.user, version: 8 });
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(rbac, 'list').mockResolvedValue({
    items: [role],
    total: 1,
    page: 1,
    page_size: 100,
  });
  const patch = vi.spyOn(rbac, 'patch').mockResolvedValue(identity.user);
  const bind = vi.spyOn(rbac, 'bind');
  render(
    <AccountRoleEditor kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  fireEvent.change(await screen.findByLabelText('Display name'), {
    target: { value: 'Updated name' },
  });
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save details and authorization' }));
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('users', identity.user.id, {
      version: 8,
      display_name: 'Updated name',
      enabled: true,
      role_ids: ['role-1'],
    })
  );
  expect(bind).not.toHaveBeenCalled();
});

it('keeps saving disabled if existing bindings cannot be loaded', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockRejectedValue(new Error('Authorization unavailable'));
  vi.spyOn(rbac, 'list').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
  const patch = vi.spyOn(rbac, 'patch');
  render(
    <AccountRoleEditor kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  expect(await screen.findByRole('alert')).toHaveTextContent('Authorization unavailable');
  expect(screen.getByRole('button', { name: 'Save details and authorization' })).toBeDisabled();
  expect(patch).not.toHaveBeenCalled();
});

it('does not clear bindings when the actor cannot read the role catalog', async () => {
  useStore.setState({ identity: { ...identity, permissions: ['rbac.users.write'] } });
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  const bindings = vi.spyOn(rbac, 'bindings');
  const patch = vi.spyOn(rbac, 'patch').mockResolvedValue(identity.user);
  render(
    <AccountRoleEditor kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />
  );
  fireEvent.change(await screen.findByLabelText('Display name'), {
    target: { value: 'Name only' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Save details and authorization' }));
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith('users', identity.user.id, {
      version: identity.user.version,
      display_name: 'Name only',
      enabled: true,
    })
  );
  expect(bindings).not.toHaveBeenCalled();
});

function renderMembers() {
  vi.spyOn(apiClient, 'get').mockImplementation(async (url) =>
    url.endsWith('/users') ? { items: [identity.user], total: 1 } : role
  );
  render(
    <MemoryRouter initialEntries={['/rbac/roles/role-1/members']}>
      <Routes>
        <Route path="/rbac/roles/:roleId/members" element={<RoleMembersPage />} />
      </Routes>
    </MemoryRouter>
  );
}

it('retries a failed catalog request without submitting the enclosing editor form', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  const list = vi.spyOn(rbac, 'list').mockRejectedValueOnce(new Error('Catalog unavailable')).mockResolvedValue({ items: [role], total: 1, page: 1, page_size: 100 });
  const patch = vi.spyOn(rbac, 'patch');
  render(<AccountRoleEditor kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />);
  expect(await screen.findByRole('alert')).toHaveTextContent('Catalog unavailable');
  expect(screen.getByRole('button', { name: 'Save details and authorization' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  expect(await screen.findByRole('checkbox', { name: 'Reader · reader' })).toBeInTheDocument();
  expect(list).toHaveBeenCalledTimes(2);
  expect(patch).not.toHaveBeenCalled();
});

it('adds unassigned members through a versioned delta operation', async () => {
  const change = vi.spyOn(rbac, 'changeRoleMembers').mockResolvedValue({ updated: true });
  renderMembers();
  await userEvent.click(screen.getByRole('tab', { name: 'Unassigned users' }));
  fireEvent.click(
    await screen.findByRole('checkbox', { name: `Select ${identity.user.username}` })
  );
  fireEvent.click(screen.getByRole('button', { name: 'Assign selected (1)' }));
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Confirm' }));
  await waitFor(() =>
    expect(change).toHaveBeenCalledExactlyOnceWith(role, [identity.user], true)
  );
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  expect(apiClient.get).toHaveBeenCalledWith(
    '/rbac/roles/role-1/users',
    expect.objectContaining({ params: expect.objectContaining({ assigned: false }) })
  );
});

it('retains members on a failed removal and requires explicit reload before retrying', async () => {
  const change = vi
    .spyOn(rbac, 'changeRoleMembers')
    .mockRejectedValue(new Error('Version conflict'));
  renderMembers();
  fireEvent.click(
    await screen.findByRole('checkbox', { name: `Select ${identity.user.username}` })
  );
  fireEvent.click(screen.getByRole('button', { name: 'Remove selected (1)' }));
  const dialog = screen.getByRole('dialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Version conflict');
  expect(within(dialog).getByRole('button', { name: 'Confirm' })).toBeDisabled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  expect(
    screen.getByRole('checkbox', { name: `Select ${identity.user.username}` })
  ).toBeChecked();
  expect(change).toHaveBeenCalledExactlyOnceWith(role, [identity.user], false);
});

it('shows members without mutation controls to a read-only actor', async () => {
  useStore.setState({
    identity: { ...identity, permissions: ['rbac.users.read', 'rbac.roles.read'] },
  });
  renderMembers();
  expect(await screen.findByText(identity.user.username)).toBeInTheDocument();
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Remove selected/ })).not.toBeInTheDocument();
});

it('keeps cross-page selection when a members request fails and is retried', async () => {
  renderMembers();
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Select operator' }));
  vi.mocked(apiClient.get).mockRejectedValueOnce(new Error('Members unavailable'));
  fireEvent.change(screen.getByRole('textbox', { name: 'Search members' }), { target: { value: 'missing' } });
  fireEvent.click(screen.getByRole('button', { name: 'Search' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Members unavailable');
  expect(screen.queryByText('No records')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Go to next page' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove operator from selection' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  expect(await screen.findByRole('checkbox', { name: 'Select operator' })).toBeChecked();
  fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
  await waitFor(() => expect(apiClient.get).toHaveBeenLastCalledWith('/rbac/roles/role-1/users', expect.objectContaining({ params: expect.objectContaining({ search: '', page: 1 }) })));
  expect(screen.getByRole('checkbox', { name: 'Select operator' })).toBeChecked();
});

it('switches member tabs with the keyboard and sends page size to the backend', async () => {
  renderMembers();
  const user = userEvent.setup();
  await screen.findByRole('checkbox', { name: 'Select operator' });
  act(() => screen.getByRole('tab', { name: 'Assigned users' }).focus());
  await user.keyboard('[ArrowRight]');
  await waitFor(() => expect(screen.getByRole('tab', { name: 'Unassigned users' })).toHaveAttribute('aria-selected', 'true'));
  expect(screen.getByRole('tabpanel')).toHaveAccessibleName('Unassigned users');
  act(() => screen.getByRole('combobox', { name: 'Page size' }).focus());
  await user.keyboard('[ArrowDown]');
  await user.click(await screen.findByRole('option', { name: '50 / page' }));
  await waitFor(() => expect(apiClient.get).toHaveBeenLastCalledWith('/rbac/roles/role-1/users', expect.objectContaining({ params: expect.objectContaining({ page_size: 50, assigned: false, page: 1 }) })));
});

it('explains the batch limit and lets users reduce cross-page selection', async () => {
  renderMembers();
  await screen.findByRole('checkbox', { name: 'Select operator' });
  vi.mocked(apiClient.get).mockImplementation(async (url, options) => {
    if (!url.endsWith('/users')) return role;
    const page = Number((options?.params as { page: number }).page);
    return {
      items: Array.from({ length: 20 }, (_, index) => ({ ...identity.user, id: `user-${page}-${index}`, username: `member-${page}-${index}` })),
      total: 120,
    };
  });
  fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
  for (let page = 1; page <= 6; page++) {
    await screen.findByRole('checkbox', { name: `Select member-${page}-0` });
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select current page' }));
    if (page < 6) fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }));
  }
  expect(screen.getByRole('alert')).toHaveTextContent('More than 100 users selected');
  expect(screen.getByRole('button', { name: 'Remove selected (120)' })).toBeDisabled();
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select current page' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove selected (100)' })).toBeEnabled();
});

it('explains a hidden catalog failure and takes the editor directly to retry without losing inputs', async () => {
  vi.spyOn(rbac, 'get').mockResolvedValue(identity.user);
  vi.spyOn(rbac, 'bindings').mockResolvedValue([]);
  vi.spyOn(rbac, 'list').mockRejectedValueOnce(new Error('Catalog unavailable')).mockResolvedValue({ items: [role], total: 1, page: 1, page_size: 20 });
  const patch = vi.spyOn(rbac, 'patch');
  render(<AccountRoleEditor inline kind="users" item={identity.user} close={vi.fn()} saved={vi.fn()} />);
  const name = await screen.findByLabelText('Display name');
  fireEvent.change(name, { target: { value: 'Unsaved name' } });
  expect(await screen.findByText(/Authorization options are loading or unavailable/)).toBeVisible();
  fireEvent.submit(name.closest('form')!);
  expect(patch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Review authorization' }));
  expect(screen.getByRole('alert')).toHaveTextContent('Catalog unavailable');
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  await screen.findByRole('checkbox', { name: 'Reader · reader' });
  await userEvent.click(screen.getByRole('tab', { name: 'Details' }));
  expect(screen.getByLabelText('Display name')).toHaveValue('Unsaved name');
  expect(screen.getByRole('button', { name: 'Save details and authorization' })).toBeEnabled();
});
