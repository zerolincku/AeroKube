import { type RefObject, useEffect, useEffectEvent } from 'react';

export function useClickOutside<T extends HTMLElement = HTMLElement>(
  ref: RefObject<T | null>,
  handler: (event: MouseEvent) => void,
  enabled = true,
) {
  const onOutsideClick = useEffectEvent((event: MouseEvent) => {
    handler(event);
  });

  useEffect(() => {
    if (!enabled) {
      return;
    }

    const listener = (event: MouseEvent) => {
      if (!ref.current || ref.current.contains(event.target as Node)) {
        return;
      }
      onOutsideClick(event);
    };

    document.addEventListener('mousedown', listener);
    return () => {
      document.removeEventListener('mousedown', listener);
    };
  }, [ref, enabled]);
}
