import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import Sidebar from '@/components/Sidebar';
import { SidebarProvider } from '@/components/ui/sidebar';
import { useStore } from '@/store/useStore';
import { can } from '@/api/modules/rbac';
import { visibleRoutes } from '@/lib/routes';
import { identity } from './rbac-fixtures';

it('filters sidebar and command routes by effective permissions', () => {
  useStore.setState({ identity });
  render(
    <MemoryRouter>
      <SidebarProvider>
        <Sidebar />
      </SidebarProvider>
    </MemoryRouter>
  );
  expect(screen.getByRole('link', { name: 'Users' })).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Roles' })).not.toBeInTheDocument();
  expect(visibleRoutes(identity).map((route) => route.path)).toEqual([
    '/',
    '/rbac/users',
    '/account',
  ]);
});
it('does not trust disabled superadmin roles', () => {
  const role = {
    id: 'admin',
    code: 'superadmin',
    name: 'Admin',
    description: '',
    enabled: false,
    builtin: true,
    version: 1,
    created_at: '',
    updated_at: '',
  };
  expect(can({ ...identity, roles: [role] }, 'rbac.roles.write')).toBe(false);
  expect(can({ ...identity, roles: [{ ...role, enabled: true }] }, 'rbac.roles.write')).toBe(true);
});
