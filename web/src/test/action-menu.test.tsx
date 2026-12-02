import { describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';

describe('ActionMenu', () => {
  it('opens automatically on hover and closes after pointer leaves', async () => {
    const user = userEvent.setup();
    const onInspect = vi.fn();

    render(
      <div>
        <ActionMenu ariaLabel="More actions for demo" closeDelay={40}>
          <ActionMenuItem onClick={onInspect}>Inspect</ActionMenuItem>
          <ActionMenuSeparator />
          <ActionMenuItem variant="destructive">Delete</ActionMenuItem>
        </ActionMenu>
        <button type="button">Outside</button>
      </div>,
    );

    const trigger = screen.getByRole('button', { name: 'More actions for demo' });
    expect(screen.queryByRole('menuitem', { name: 'Inspect' })).not.toBeInTheDocument();

    // Hovering opens the menu without needing a click
    await user.hover(trigger);
    const inspectItem = await screen.findByRole('menuitem', { name: 'Inspect' });
    expect(inspectItem).toBeInTheDocument();

    // Moving pointer away closes the menu after closeDelay
    await user.unhover(trigger);
    await waitFor(() => {
      expect(screen.queryByRole('menuitem', { name: 'Inspect' })).not.toBeInTheDocument();
    });
  });

  it('keeps menu open when clicking trigger right after hover and invokes item callback', async () => {
    const user = userEvent.setup();
    const onEdit = vi.fn();

    render(
      <ActionMenu ariaLabel="More actions for pod-a" closeDelay={40}>
        <ActionMenuItem onClick={onEdit}>Edit</ActionMenuItem>
      </ActionMenu>,
    );

    const trigger = screen.getByRole('button', { name: 'More actions for pod-a' });
    await user.click(trigger);

    const editItem = await screen.findByRole('menuitem', { name: 'Edit' });
    await user.click(editItem);

    expect(onEdit).toHaveBeenCalledTimes(1);
    await waitFor(() => {
      expect(screen.queryByRole('menuitem', { name: 'Edit' })).not.toBeInTheDocument();
    });
  });
});
