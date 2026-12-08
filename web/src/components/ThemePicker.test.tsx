import { render, screen, fireEvent } from '@testing-library/react';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { ThemePicker } from './ThemePicker';
import { useStore } from '../store/useStore';
import { SidebarProvider } from './ui/sidebar';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

describe('ThemePicker', () => {
  beforeEach(() => {
    useStore.setState({ theme: 'system', themeColor: 'zinc', density: 'default' });
  });

  it('renders theme picker trigger', () => {
    render(
      <SidebarProvider>
        <ThemePicker isCollapsed={false} />
      </SidebarProvider>
    );
    expect(screen.getByRole('button')).toBeInTheDocument();
  });

  it('allows changing theme', () => {
    render(
      <SidebarProvider>
        <ThemePicker isCollapsed={false} />
      </SidebarProvider>
    );

    const trigger = screen.getByRole('button');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');

    // Open popover
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute('aria-expanded', 'true');

    // Click dark theme
    const darkButton = screen.getByRole('button', { name: /common\.theme\.dark/i });
    fireEvent.click(darkButton);

    expect(useStore.getState().theme).toBe('dark');
    expect(darkButton).toHaveAttribute('aria-pressed', 'true');

    // Escape dismisses popover
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('allows changing theme color', () => {
    render(
      <SidebarProvider>
        <ThemePicker isCollapsed={false} />
      </SidebarProvider>
    );

    // Open popover
    fireEvent.click(screen.getByRole('button'));

    // Click blue color
    const blueButton = screen.getByRole('button', { name: /sidebar\.accentColor blue/i });
    fireEvent.click(blueButton);

    expect(useStore.getState().themeColor).toBe('blue');
    expect(blueButton).toHaveAttribute('aria-pressed', 'true');
  });

  it('allows changing UI density', () => {
    render(
      <SidebarProvider>
        <ThemePicker isCollapsed={false} />
      </SidebarProvider>
    );

    fireEvent.click(screen.getByRole('button'));

    const compactButton = screen.getByRole('button', { name: /sidebar\.densityCompact/i });
    fireEvent.click(compactButton);

    expect(useStore.getState().density).toBe('compact');
    expect(compactButton).toHaveAttribute('aria-pressed', 'true');
  });
});
