import { useEffect, useRef } from 'react';
import { useStore } from '@/store/useStore';

/**
 * Closes a modal overlay (Sheet/Dialog) whenever the global AI assistant panel
 * is opened or triggered via launchAiPrompt, preventing Radix modal layers from
 * covering or trapping focus over the AI drawer.
 */
export function useCloseOnAiOpen(open: boolean, onClose: () => void) {
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    if (!open) return;
    let prevSeq = useStore.getState().aiOpenSeq;
    return useStore.subscribe((state) => {
      if (state.aiOpenSeq !== prevSeq) {
        prevSeq = state.aiOpenSeq;
        onCloseRef.current();
      }
    });
  }, [open]);
}
