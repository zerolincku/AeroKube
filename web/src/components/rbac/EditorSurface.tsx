import type { ReactNode } from 'react';
import { Modal } from './shared';

export function EditorSurface({
  inline = false,
  children,
  ...props
}: {
  inline?: boolean;
  children: ReactNode;
  title: string;
  description?: string;
  close: () => void;
  busy?: boolean;
  wide?: boolean;
}) {
  return inline ? (
    <div className="min-w-0">{children}</div>
  ) : (
    <Modal {...props}>{children}</Modal>
  );
}
