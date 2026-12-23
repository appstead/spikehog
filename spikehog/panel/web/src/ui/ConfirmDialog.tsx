import type { ComponentChildren } from 'preact';
import { useEffect, useId, useRef } from 'preact/hooks';

import { t } from '../i18n';

import { Toasts } from './toast';

type ConfirmDialogProps = {
  /** An icon at its size (20) for what is about to happen. */
  readonly icon: ComponentChildren;
  readonly title: string;
  readonly children: ComponentChildren;
  readonly confirmLabel: string;
  readonly busy: boolean;
  readonly onConfirm: () => void;
  readonly onCancel: () => void;
};

/**
 * Asks before an action that cannot be undone; only for those. Render it while the question is open: it
 * opens as a modal (focus stays inside, Esc cancels) and lands on Скасувати, the safe answer.
 */
export function ConfirmDialog({ icon, title, children, confirmLabel, busy, onConfirm, onCancel }: ConfirmDialogProps) {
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
      class="dialog card"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-text`}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) {
          onCancel();
        }
      }}
    >
      <div class="dialog-head">
        <span class="dialog-icon" aria-hidden="true">
          {icon}
        </span>
        <div>
          <h2 id={`${id}-title`}>{title}</h2>
          <p id={`${id}-text`}>{children}</p>
        </div>
      </div>
      <div class="dialog-actions">
        <button type="button" class="button button-secondary" autofocus disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </button>
        <button type="button" class="button button-danger" disabled={busy} onClick={onConfirm}>
          {confirmLabel}
        </button>
      </div>
      <Toasts />
    </dialog>
  );
}
