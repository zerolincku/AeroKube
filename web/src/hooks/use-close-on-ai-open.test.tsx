import { act, render } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useStore } from '@/store/useStore';
import { useCloseOnAiOpen } from './use-close-on-ai-open';

function OverlayHarness({ open, onClose }: { open: boolean; onClose: () => void }) {
  useCloseOnAiOpen(open, onClose);
  return null;
}

describe('useCloseOnAiOpen', () => {
  beforeEach(() => {
    useStore.setState({
      aiViewMode: 'minimized',
      aiPendingLaunch: null,
      aiOpenSeq: 0,
    });
  });

  it('closes an open overlay when launchAiPrompt is called', () => {
    const onClose = vi.fn();
    render(<OverlayHarness open={true} onClose={onClose} />);

    act(() => {
      useStore.getState().launchAiPrompt({ prompt: 'Diagnose node k3s-master' });
    });

    expect(onClose).toHaveBeenCalledTimes(1);
    expect(useStore.getState().aiViewMode).toBe('drawer');
  });

  it('closes both outer and nested overlays simultaneously on launchAiPrompt', () => {
    const closeOuter = vi.fn();
    const closeInner = vi.fn();
    render(
      <>
        <OverlayHarness open={true} onClose={closeOuter} />
        <OverlayHarness open={true} onClose={closeInner} />
      </>,
    );

    act(() => {
      useStore.getState().launchAiPrompt({ prompt: 'Diagnose pod' });
    });

    expect(closeOuter).toHaveBeenCalledTimes(1);
    expect(closeInner).toHaveBeenCalledTimes(1);
  });

  it('closes an open overlay when setAiViewMode opens drawer or fullscreen, but not when minimized', () => {
    const onClose = vi.fn();
    render(<OverlayHarness open={true} onClose={onClose} />);

    act(() => {
      useStore.getState().setAiViewMode('minimized');
    });
    expect(onClose).not.toHaveBeenCalled();

    act(() => {
      useStore.getState().setAiViewMode('drawer');
    });
    expect(onClose).toHaveBeenCalledTimes(1);

    act(() => {
      useStore.getState().setAiViewMode('fullscreen');
    });
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('does not close overlays that are closed or opened after a prior AI launch', () => {
    const onClose = vi.fn();
    const { rerender } = render(<OverlayHarness open={false} onClose={onClose} />);

    act(() => {
      useStore.getState().launchAiPrompt({ prompt: 'Diagnose node' });
    });
    expect(onClose).not.toHaveBeenCalled();

    rerender(<OverlayHarness open={true} onClose={onClose} />);
    expect(onClose).not.toHaveBeenCalled();
  });
});
