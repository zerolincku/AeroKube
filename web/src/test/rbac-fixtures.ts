import type { Identity } from '@/api/modules/rbac';
export const identity: Identity = {
  user: {
    id: 'user-1',
    username: 'operator',
    display_name: 'Operator',
    enabled: true,
    must_change_password: false,
    version: 3,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  },
  roles: [],
  permissions: ['rbac.users.read'],
};
