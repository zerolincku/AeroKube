import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import i18n from '@/i18n';
import { apiClient } from '@/api/client';
import type { Audit } from '@/api/modules/rbac';
import Audits from '@/pages/rbac/Audits';
import { auditAction, auditActions, auditChanges, auditPeople, safeAuditDetails } from '@/pages/rbac/audit-display';

const audit: Audit = {
  id: 1, actor_id: 'actor-uuid', target_id: 'target-uuid', action: 'users.update',
  created_at: '2026-09-27T00:00:00Z', request_id: 'trace-1', details: {
    actor_snapshot: { username: 'admin', display_name: 'Administrator' },
    target_snapshot: { username: 'alice', display_name: 'Alice' },
    before: { user: { display_name: 'Alice', enabled: true }, roles: [{ id: 'old', name: 'Reader', code: 'reader' }] },
    after: { user: { display_name: 'Alice Chen', enabled: false }, roles: [{ id: 'new', name: 'Editor', code: 'editor' }] },
  },
};

afterEach(() => vi.restoreAllMocks());

it('shows names and readable changes, with technical identifiers collapsed', async () => {
  const user = userEvent.setup();
  vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [audit], total: 1 });
  render(<Audits />);
  const table = within(await screen.findByRole('table'));
  expect(table.getByText('admin')).toBeInTheDocument();
  expect(table.getByText('alice')).toBeInTheDocument();
  expect(table.getByText('Alice')).toBeInTheDocument();
  expect(screen.queryByText('actor-uuid')).not.toBeInTheDocument();
  await user.click(table.getByRole('button', { name: 'Details' }));
  const dialog = within(screen.getByRole('dialog'));
  expect(dialog.getByText('Alice Chen')).toBeVisible();
  expect(dialog.getByText('Removed: Reader · reader')).toBeVisible();
  expect(dialog.getByText('Added: Editor · editor')).toBeVisible();
  const technical = dialog.getByText('Technical details').closest('details');
  expect(technical).not.toHaveAttribute('open');
  expect(technical).toHaveTextContent('trace-1');
  await user.keyboard('[Escape]');
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  await waitFor(() => expect(document.body.style.pointerEvents).not.toBe('none'));
});

it('filters by readable operation labels and names without fetching user directories', async () => {
  const user = userEvent.setup();
  const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [], total: 0 });
  render(<Audits />);
  await screen.findByText('No records');
  fireEvent.change(screen.getByLabelText('Search names, usernames or codes'), { target: { value: 'Alice' } });
  act(() => screen.getByRole('combobox', { name: 'Action' }).focus());
  await user.keyboard('[ArrowDown]');
  await user.click(await screen.findByRole('option', { name: 'Update user' }));
  expect(screen.getByRole('combobox', { name: 'Action' })).toHaveTextContent('Update user');
  fireEvent.click(screen.getByRole('button', { name: 'Search' }));
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/audit-logs', expect.objectContaining({ params: expect.objectContaining({ search: 'Alice', action: 'users.update' }) })));
  expect(get.mock.calls.every(([path]) => path === '/rbac/audit-logs')).toBe(true);
  expect(screen.queryByLabelText('Actor UUID')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Target identifier')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
  expect(screen.getByRole('combobox', { name: 'Action' })).toHaveTextContent('All operations');
  expect(screen.getByLabelText('Search names, usernames or codes')).toHaveValue('');
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/audit-logs', expect.objectContaining({ params: { page: 1, page_size: 20 } })));
  fireEvent.click(screen.getByRole('button', { name: 'Search' }));
  expect(get.mock.calls.at(-1)?.[1]?.params).not.toHaveProperty('action');
});

it('submits picker values as ISO timestamps and validates and clears the time range', async () => {
  const user = userEvent.setup();
  const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ items: [], total: 0 });
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  render(<Audits />);
  await screen.findByText('No records');
  await user.click(screen.getByLabelText('Time range'));
  const panel = within(screen.getByRole('dialog', { name: 'Time range' }));
  const day = panel.getAllByRole('button').find((button) => button.getAttribute('data-day') === today.toLocaleDateString());
  expect(day).toBeDefined();
  await user.click(day!);
  expect(screen.getByRole('combobox', { name: 'To (exclusive) Hour' })).toBeDisabled();
  const sameDay = panel.getAllByRole('button').find((button) => button.getAttribute('data-day') === today.toLocaleDateString());
  await user.click(sameDay!);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Apply' })).toBeEnabled();
  expect(get).toHaveBeenCalledTimes(1);
  act(() => screen.getByRole('combobox', { name: 'To (exclusive) Hour' }).focus());
  await user.keyboard('[ArrowDown]');
  await user.click(await screen.findByRole('option', { name: '01' }));
  await user.click(screen.getByRole('button', { name: 'Apply' }));
  await user.click(screen.getByRole('button', { name: 'Search' }));
  const end = new Date(today);
  end.setDate(end.getDate() + 1);
  end.setHours(1);
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/audit-logs', expect.objectContaining({
    params: { page: 1, page_size: 20, from: today.toISOString(), to: end.toISOString() },
  })));
  await user.click(screen.getByRole('button', { name: 'Clear filters' }));
  expect(screen.getByLabelText('Time range')).toHaveTextContent('Select time range');
  expect(screen.queryByLabelText('From (inclusive)')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('To (exclusive)')).not.toBeInTheDocument();
  await waitFor(() => expect(get).toHaveBeenLastCalledWith('/rbac/audit-logs', expect.objectContaining({ params: { page: 1, page_size: 20 } })));
});

it('handles historical and unknown events without fabricating names or exposing secrets', () => {
  expect(auditPeople({ ...audit, details: { before: { resource: { name: 'Deleted role', code: 'reader' } } } }, i18n.t)).toEqual({ actor: 'Name not recorded', target: 'Deleted role · reader' });
  expect(auditPeople({ ...audit, details: { before: { id: 'actor-uuid', username: 'admin', display_name: 'Original name' } } }, i18n.t).actor).toBe('Original name · admin');
  expect(auditAction('future.operation', i18n.t)).toBe('Other operation');
  expect(auditChanges({ ...audit, details: null }, i18n.t)).toEqual([]);
  expect(safeAuditDetails({ password_hash: 'secret', nested: { access_token: 'token' }, must_change_password: true })).toEqual({ password_hash: '[REDACTED]', nested: { access_token: '[REDACTED]' }, must_change_password: true });
});

it('renders affected members and ignores unchanged bindings or internal versions', () => {
  const memberAudit = { ...audit, action: 'roles.members.add', details: {
    before: { resource: { name: 'Reader', version: 1 } },
    after: { resource: { name: 'Reader', version: 2 } },
    operation: { members: [{ username: 'alice', display_name: 'Alice' }] },
  } };
  expect(auditChanges(memberAudit, i18n.t)).toEqual([{ field: 'Affected members', before: '—', after: 'Alice · alice' }]);
});

it.each(['en', 'zh-CN'])('translates every supported operation in %s', async (language) => {
  await i18n.changeLanguage(language);
  for (const action of auditActions) {
    const text = auditAction(action, i18n.t);
    expect(text).not.toContain('rbac.audit.');
    expect(text).not.toBe(action);
  }
});

it('does not show an empty state on request failure', async () => {
  vi.spyOn(apiClient, 'get').mockRejectedValue(new Error('Audit unavailable'));
  render(<Audits />);
  expect(await screen.findByRole('alert')).toHaveTextContent('Audit unavailable');
  expect(screen.queryByText('No data')).not.toBeInTheDocument();
});
