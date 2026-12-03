import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { vi } from 'vitest';
import { rbac, type Entry, type Page } from '@/api/modules/rbac';
import { BindingSelector } from '@/pages/rbac/BindingSelector';

const first: Entry = {
  id: 'first', code: 'reader', name: 'Reader', enabled: true, builtin: false,
  description: '', version: 1, created_at: '', updated_at: '',
};
const second = { ...first, id: 'second', code: 'writer', name: 'Writer' };
const existing = { ...first, id: 'existing', code: 'existing', name: 'Existing' };

afterEach(() => vi.restoreAllMocks());

it('requests only the current backend page and preserves off-page assignments', async () => {
  const list = vi.spyOn(rbac, 'list').mockImplementation(async (_kind, query) => ({
    items: query.search ? [second] : query.page === 1 ? [first] : [second],
    total: query.search ? 1 : 10000, page: Number(query.page), page_size: Number(query.page_size),
  }));
  const changed = vi.fn();
  const ready = vi.fn();
  const submitted = vi.fn();
  function Editor() {
    const [selected, setSelected] = useState<Entry[]>([existing]);
    return <form onSubmit={submitted}><BindingSelector kind="roles" selected={selected} onReady={ready}
      onChange={(values) => { changed(values); setSelected(values); }} /></form>;
  }
  render(<Editor />);
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Reader · reader' }));
  expect(list).toHaveBeenCalledTimes(1);
  expect(list).toHaveBeenLastCalledWith('roles', { page: 1, page_size: 20, search: '' }, expect.any(AbortSignal));
  fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }));
  expect(await screen.findByRole('checkbox', { name: 'Writer · writer' })).not.toBeChecked();
  expect(submitted).not.toHaveBeenCalled();
  expect(list).toHaveBeenLastCalledWith('roles', { page: 2, page_size: 20, search: '' }, expect.any(AbortSignal));
  fireEvent.click(screen.getByRole('button', { name: 'Select current page' }));
  expect(changed).toHaveBeenLastCalledWith([existing, first, second]);
  fireEvent.click(screen.getByRole('button', { name: 'Clear current page' }));
  expect(changed).toHaveBeenLastCalledWith([existing, first]);
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'server search' } });
  await waitFor(() => expect(list).toHaveBeenLastCalledWith('roles', { page: 1, page_size: 20, search: 'server search' }, expect.any(AbortSignal)));
  expect(await screen.findByRole('checkbox', { name: 'Writer · writer' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove Reader from selection' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled();
});

it('ignores stale search responses and retains selections on failed queries', async () => {
  let resolveOld!: (page: Page<Entry>) => void;
  const list = vi.spyOn(rbac, 'list')
    .mockResolvedValueOnce({ items: [first], total: 1, page: 1, page_size: 20 })
    .mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve; }))
    .mockResolvedValueOnce({ items: [second], total: 1, page: 1, page_size: 20 })
    .mockRejectedValueOnce(new Error('Catalog unavailable'))
    .mockResolvedValue({ items: [second], total: 1, page: 1, page_size: 20 });
  const ready = vi.fn();
  render(<BindingSelector kind="roles" selected={[existing]} onReady={ready} onChange={vi.fn()} />);
  await screen.findByRole('checkbox', { name: 'Reader · reader' });
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'old' } });
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'new' } });
  await screen.findByRole('checkbox', { name: 'Writer · writer' });
  expect(list.mock.calls[1][2]?.aborted).toBe(true);
  await act(async () => resolveOld({ items: [first], total: 1, page: 1, page_size: 20 }));
  expect(screen.queryByRole('checkbox', { name: 'Reader · reader' })).not.toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'failed' } });
  expect(await screen.findByRole('alert')).toHaveTextContent('Catalog unavailable');
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(screen.getByRole('button', { name: 'Remove Existing from selection' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
  await screen.findByRole('checkbox', { name: 'Writer · writer' });
  expect(ready).toHaveBeenLastCalledWith(true);
});
