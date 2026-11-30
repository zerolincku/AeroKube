import { act, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import userEvent from '@testing-library/user-event';
import { vi } from 'vitest';
import { DateTimeRangePicker, type DateTimeRange } from '@/components/ui/date-time-range-picker';

it('edits both endpoints in one panel and commits only a valid complete range', async () => {
  const changed = vi.fn();
  function TestPicker() {
    const [value, setValue] = useState<DateTimeRange | undefined>({ from: new Date(2026, 8, 27, 8, 15), to: new Date(2026, 8, 27, 9, 30) });
    return <DateTimeRangePicker label="Time range" value={value} onChange={(next) => { changed(next); setValue(next); }} />;
  }
  const user = userEvent.setup();
  render(<TestPicker />);
  expect(screen.getByLabelText('Time range')).toHaveTextContent('08:15');
  expect(screen.getByLabelText('Time range')).toHaveTextContent('09:30');
  await user.click(screen.getByLabelText('Time range'));
  const panel = within(screen.getByRole('dialog', { name: 'Time range' }));
  act(() => panel.getByRole('combobox', { name: 'From (inclusive) Hour' }).focus());
  await user.keyboard('[ArrowDown]');
  await user.click(await screen.findByRole('option', { name: '10' }));
  expect(panel.getByRole('alert')).toHaveTextContent('The end time must be later than the start time.');
  expect(panel.getByRole('button', { name: 'Apply' })).toBeDisabled();
  expect(changed).not.toHaveBeenCalled();
  act(() => panel.getByRole('combobox', { name: 'To (exclusive) Hour' }).focus());
  await user.keyboard('[ArrowDown]');
  await user.click(await screen.findByRole('option', { name: '11' }));
  await user.click(panel.getByRole('button', { name: 'Apply' }));
  expect(changed).toHaveBeenLastCalledWith({ from: new Date(2026, 8, 27, 10, 15), to: new Date(2026, 8, 27, 11, 30) });
  await user.click(screen.getByLabelText('Time range'));
  await user.click(screen.getByRole('button', { name: 'Last 7 days' }));
  await user.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(changed).toHaveBeenCalledTimes(1);
  expect(screen.getByLabelText('Time range')).toHaveTextContent('10:15');
  await user.click(screen.getByLabelText('Time range'));
  await user.click(screen.getByRole('button', { name: 'Clear range' }));
  expect(changed).toHaveBeenLastCalledWith(undefined);
  expect(screen.getByLabelText('Time range')).toHaveTextContent('Select time range');
});

it('selects a calendar range with two clicks through a single entry point', async () => {
  const changed = vi.fn();
  const user = userEvent.setup();
  render(<DateTimeRangePicker label="Time range" value={{ from: new Date(2026, 8, 27), to: new Date(2026, 8, 29) }} onChange={changed} />);
  await user.click(screen.getByLabelText('Time range'));
  await user.click(screen.getByRole('button', { name: /September 25/ }));
  expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: /September 28/ }));
  await user.click(screen.getByRole('button', { name: 'Apply' }));
  expect(changed).toHaveBeenLastCalledWith({ from: new Date(2026, 8, 25), to: new Date(2026, 8, 29) });
});

it.each([
  { month: 8, day: 30, label: /September 30/ },
  { month: 2, day: 8, label: /March 8/ },
  { month: 10, day: 1, label: /November 1st,/ },
])('includes a whole local day at month $month day $day', async ({ month, day, label }) => {
  const changed = vi.fn();
  const user = userEvent.setup();
  render(<DateTimeRangePicker label="Time range" value={{ from: new Date(2026, month, day), to: new Date(2026, month, day + 1) }} onChange={changed} />);
  await user.click(screen.getByLabelText('Time range'));
  await user.click(screen.getByRole('button', { name: label }));
  await user.click(screen.getByRole('button', { name: label }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Apply' })).toBeEnabled();
  await user.click(screen.getByRole('button', { name: 'Apply' }));
  expect(changed).toHaveBeenLastCalledWith({ from: new Date(2026, month, day), to: new Date(2026, month, day + 1) });
});

it('keeps incomplete ranges uncommitted and reflects parent resets', async () => {
  const changed = vi.fn();
  const user = userEvent.setup();
  const { rerender } = render(<DateTimeRangePicker label="Time range" onChange={changed} />);
  await user.click(screen.getByLabelText('Time range'));
  expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Last 24 hours' }));
  expect(changed).not.toHaveBeenCalled();
  await user.keyboard('[Escape]');
  await user.click(screen.getByLabelText('Time range'));
  expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Last 24 hours' }));
  await user.click(screen.getByRole('button', { name: 'Apply' }));
  const range = changed.mock.lastCall![0] as DateTimeRange;
  expect(range.to.getTime() - range.from.getTime()).toBe(24 * 3600000);
  rerender(<DateTimeRangePicker label="Time range" value={range} onChange={changed} />);
  expect(screen.getByLabelText('Time range')).not.toHaveTextContent('Select time range');
  rerender(<DateTimeRangePicker label="Time range" onChange={changed} />);
  expect(screen.getByLabelText('Time range')).toHaveTextContent('Select time range');
});
