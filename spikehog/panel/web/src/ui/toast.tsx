import { CircleCheck, Info, ShieldAlert, X } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { t } from '../i18n';

export interface ToastAction {
  readonly label: string;
  readonly run: () => void;
}

export interface Toast {
  readonly id: number;
  readonly tone: 'success' | 'info' | 'error';
  readonly text: string;
  readonly action?: ToastAction;
}

/** How long a toast stays; one with an action (undo) or a long text stays longer. */
const showMs = 6000;
const showLongMs = 12_000;
const longText = 90;

let toasts: readonly Toast[] = [];
let nextId = 1;
const listeners = new Set<(t: readonly Toast[]) => void>();

function publish(next: readonly Toast[]): void {
  toasts = next;
  for (const l of listeners) {
    l(toasts);
  }
}

export function dismissToast(id: number): void {
  publish(toasts.filter((t) => t.id !== id));
}

/** Shows a toast at the bottom of the screen; the newest three stay visible. */
export function showToast(t: Omit<Toast, 'id'>): void {
  const id = nextId++;
  publish([...toasts, { ...t, id }].slice(-3));
  setTimeout(() => {
    dismissToast(id);
  }, t.action === undefined && t.text.length < longText ? showMs : showLongMs);
}

const icons = { success: CircleCheck, info: Info, error: ShieldAlert } as const;

export function Toasts() {
  const [list, setList] = useState(toasts);

  useEffect(() => {
    listeners.add(setList);

    return () => {
      listeners.delete(setList);
    };
  }, []);

  return (
    <div class="toasts" role="status" aria-live="polite">
      {list.map((toast) => {
        const Icon = icons[toast.tone];

        return (
          <div key={toast.id} class={`toast toast-${toast.tone}`}>
            <Icon size={18} aria-hidden="true" />
            <p>{toast.text}</p>
            {toast.action !== undefined && (
              <button
                type="button"
                class="toast-action"
                onClick={() => {
                  dismissToast(toast.id);
                  toast.action?.run();
                }}
              >
                {toast.action.label}
              </button>
            )}
            <button
              type="button"
              class="icon-button toast-close"
              aria-label={t('common.close')}
              onClick={() => {
                dismissToast(toast.id);
              }}
            >
              <X size={16} />
            </button>
          </div>
        );
      })}
    </div>
  );
}
