import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CommandPalette } from './CommandPalette';
import { useStore } from '@/store/useStore';
import { identity } from '@/test/rbac-fixtures';

describe('CommandPalette', () => {
  beforeEach(() => {
    useStore.setState({
      identity: { ...identity, permissions: ['*'] },
    });
  });

  it('closes on Escape and resets query when reopened', () => {
    const onClose = vi.fn();
    const { rerender } = render(
      <MemoryRouter>
        <CommandPalette isOpen onClose={onClose} />
      </MemoryRouter>,
    );

    expect(screen.getByRole('dialog')).toBeInTheDocument();
    const input = screen.getByRole('textbox');
    expect(input).toHaveFocus();
    fireEvent.change(input, { target: { value: 'Clusters' } });
    expect(input).toHaveValue('Clusters');

    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);

    rerender(
      <MemoryRouter>
        <CommandPalette isOpen={false} onClose={onClose} />
      </MemoryRouter>,
    );
    rerender(
      <MemoryRouter>
        <CommandPalette isOpen onClose={onClose} />
      </MemoryRouter>,
    );

    expect(screen.getByRole('textbox')).toHaveValue('');
  });
});
