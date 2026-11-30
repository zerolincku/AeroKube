import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { UserMenu } from './UserMenu';
import { useStore } from '../store/useStore';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

describe('UserMenu', () => {
  const logoutSpy = vi.fn(async () => {
    useStore.setState({ isAuthenticated: false, identity: null, currentUser: null });
  });

  beforeEach(() => {
    logoutSpy.mockClear();
    useStore.setState({
      isAuthenticated: true,
      currentUser: {
        id: '1',
        name: 'Admin User',
        email: 'admin@example.com',
        role: 'Administrator',
        status: 'Active',
      },
      logout: logoutSpy,
    });
  });

  it('opens user popover, closes on Escape, and signs out', async () => {
    render(
      <MemoryRouter>
        <UserMenu isCollapsed={false} />
      </MemoryRouter>,
    );

    const trigger = screen.getByRole('button');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');

    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByRole('button', { name: /common\.actions\.signOut/i })).toBeInTheDocument();

    fireEvent.keyDown(document, { key: 'Escape' });
    expect(trigger).toHaveAttribute('aria-expanded', 'false');

    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole('button', { name: /common\.actions\.signOut/i }));

    await waitFor(() => expect(logoutSpy).toHaveBeenCalledTimes(1));
    expect(useStore.getState().isAuthenticated).toBe(false);
  });
});
