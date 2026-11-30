import { useEffect, useEffectEvent } from 'react';

type KeyboardShortcutOptions = {
  ctrlOrMetaKey?: boolean;
  preventDefault?: boolean;
  enabled?: boolean;
};

export function useKeyboardShortcut(
  key: string,
  callback: (event: KeyboardEvent) => void,
  options: KeyboardShortcutOptions = {},
) {
  const {
    ctrlOrMetaKey = false,
    preventDefault = false,
    enabled = true,
  } = options;

  const onKeyMatch = useEffectEvent((event: KeyboardEvent) => {
    callback(event);
  });

  useEffect(() => {
    if (!enabled) {
      return;
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== key.toLowerCase()) {
        return;
      }

      if (ctrlOrMetaKey && !event.metaKey && !event.ctrlKey) {
        return;
      }

      if (preventDefault) {
        event.preventDefault();
      }

      onKeyMatch(event);
    };

    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [key, ctrlOrMetaKey, preventDefault, enabled]);
}
