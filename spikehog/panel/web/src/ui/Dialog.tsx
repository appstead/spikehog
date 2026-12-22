import type { ComponentChildren } from 'preact';
import { useEffect, useId, useRef } from 'preact/hooks';

import { Toasts } from './toast';

type DialogProps = {
  /** An icon at its size (20) for what the dialog is about. */
  readonly icon: ComponentChildren;
  readonly tone: 'brand' | 'allowed';
  readonly title: string;
  readonly text: string;
  /** Esc does nothing while busy. */
  readonly busy: boolean;
  readonly onClose: () => void;
  readonly children: ComponentChildren;
};

/**
 * A modal for a form or a result: render it while it is open (focus stays inside, Esc closes). Questions
 * before an action that cannot be undone use ConfirmDialog instead.
 */
export function Dialog({ icon, tone, title, text, busy, onClose, children }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();

  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();

    return () => {
      dialog?.close();
    };
  }, []);

  return (
    <dialog
      ref={ref}
      class="dialog dialog-wide card"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-text`}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) {
          onClose();
        }
      }}
    >
      <div class="dialog-head">
        <span class={`dialog-icon dialog-icon-${tone}`} aria-hidden="true">
          {icon}
        </span>
        <div>
          <h2 id={`${id}-title`}>{title}</h2>
          <p id={`${id}-text`}>{text}</p>
        </div>
      </div>
      {children}
      <Toasts />
    </dialog>
  );
}
