import { lazy, Suspense } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom';
import { vi } from 'vitest';
import Layout from '@/components/Layout';
import ResourceWorkspace from '@/pages/rbac/ResourceWorkspace';
import { apiClient } from '@/api/client';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

it('keeps the shell mounted while a detail module and its API load', async () => {
  useStore.setState({ identity });
  let resolveModule!: (module: { default: typeof ResourceWorkspace }) => void;
  const Detail = lazy(() => new Promise<{ default: typeof ResourceWorkspace }>((resolve) => {
    resolveModule = resolve;
  }));
  let resolveUser!: (user: typeof identity.user) => void;
  vi.spyOn(apiClient, 'get').mockImplementation(() => new Promise((resolve) => {
    resolveUser = resolve;
  }));
  render(
    <MemoryRouter initialEntries={['/rbac/users']}>
      <Suspense fallback={<div>Global loading</div>}>
        <Routes>
          <Route element={<Layout />}>
            <Route path="/rbac/users" element={<Link to="/rbac/users/user-1">Open detail</Link>} />
            <Route path="/rbac/users/:resourceId" element={<Detail kind="users" />} />
          </Route>
        </Routes>
      </Suspense>
    </MemoryRouter>
  );
  const sidebar = screen.getByRole('link', { name: 'Users' });
  const header = screen.getByRole('banner');
  fireEvent.click(screen.getByRole('link', { name: 'Open detail' }));
  expect(await within(screen.getByRole('main')).findByRole('status')).toHaveTextContent('Loading');
  expect(sidebar).toBeVisible();
  expect(header).toBeVisible();
  expect(screen.queryByText('Global loading')).not.toBeInTheDocument();
  await act(async () => resolveModule({ default: ResourceWorkspace }));
  expect(within(screen.getByRole('main')).getByRole('status')).toHaveTextContent('Loading');
  expect(sidebar).toBeVisible();
  expect(header).toBeVisible();
  await act(async () => resolveUser(identity.user));
  expect(await screen.findByRole('heading', { name: 'Operator', level: 1 })).toBeInTheDocument();
  expect(header).toBeVisible();
  expect(sidebar).toBeVisible();
  vi.restoreAllMocks();
});
