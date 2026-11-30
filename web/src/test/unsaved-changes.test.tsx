import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, Link, RouterProvider, useNavigate } from 'react-router-dom';
import { vi } from 'vitest';
import { PermissionEditor } from '@/pages/rbac/PermissionEditor';
import { rbac, type Entry } from '@/api/modules/rbac';

function Editor() {
  const navigate = useNavigate();
  return <>
    <Link to="/list">Permission list</Link>
    <PermissionEditor inline close={() => navigate('/list')} saved={() => navigate('/list')} />
  </>;
}

function setup() {
  const router = createMemoryRouter([
    { path: '/edit', element: <Editor /> },
    { path: '/list', element: <h1>Saved permissions</h1> },
  ], { initialEntries: ['/list', '/edit'] });
  render(<RouterProvider router={router} />);
  return router;
}

afterEach(() => vi.restoreAllMocks());

it('protects link navigation, cancel and browser back while keeping unsaved input', async () => {
  const router = setup();
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Unsaved permission' } });
  fireEvent.click(screen.getByRole('link', { name: 'Permission list' }));
  expect(await screen.findByRole('dialog')).toHaveTextContent('Unsaved changes');
  fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
  expect(screen.getByLabelText('Name')).toHaveValue('Unsaved permission');
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(await screen.findByRole('dialog')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
  await act(() => router.navigate(-1));
  expect(await screen.findByRole('dialog')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Discard and leave' }));
  expect(await screen.findByRole('heading', { name: 'Saved permissions' })).toBeInTheDocument();
  router.dispose();
});

it('warns on tab closure only with changed fields and allows successful save navigation', async () => {
  vi.spyOn(rbac, 'create').mockResolvedValue({} as never);
  const router = setup();
  const clean = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(clean);
  expect(clean.defaultPrevented).toBe(false);
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: 'orders.read' } });
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Read orders' } });
  const dirty = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(dirty);
  expect(dirty.defaultPrevented).toBe(true);
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Saved permissions' })).toBeInTheDocument());
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  router.dispose();
});

it('keeps the guard after a failed save', async () => {
  vi.spyOn(rbac, 'create').mockRejectedValue(new Error('Service unavailable'));
  const router = setup();
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: 'orders.read' } });
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Read orders' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Service unavailable');
  fireEvent.click(screen.getByRole('link', { name: 'Permission list' }));
  expect(await screen.findByRole('dialog')).toBeInTheDocument();
  router.dispose();
});

it('requires confirmation before reloading a conflict and resets the dirty baseline', async () => {
  const permission: Entry = { id: 'permission-1', code: 'orders.read', name: 'Read orders', description: '', enabled: true, builtin: false, version: 1, created_at: '', updated_at: '' };
  vi.spyOn(rbac, 'patch').mockRejectedValue(new Error('Version conflict'));
  const get = vi.spyOn(rbac, 'get').mockResolvedValue({ ...permission, name: 'Server name', version: 2 });
  render(<PermissionEditor inline item={permission} close={vi.fn()} saved={vi.fn()} />);
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'My edit' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await screen.findByRole('alert');
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  expect(await screen.findByRole('dialog')).toHaveTextContent('Reloading will replace');
  fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
  expect(screen.getByLabelText('Name')).toHaveValue('My edit');
  expect(get).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  fireEvent.click(screen.getByRole('button', { name: 'Discard and reload' }));
  await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Server name'));
  const clean = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(clean);
  expect(clean.defaultPrevented).toBe(false);
});
