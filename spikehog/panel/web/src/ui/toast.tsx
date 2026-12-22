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
const listeners = new Set<() => void>();

/** The places toasts can show in; only the newest does: an open dialog, else the screen. */
let hosts: readonly symbol[] = [];

function publish(next: readonly Toast[]): void {
  toasts = next;
  for (const l of listeners) {
    l();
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

/**
 * Shows the toasts. The screen has one, and so has every modal dialog: what is behind an open modal is
 * dimmed, cannot be clicked and is not read out, so there the dialog's own takes over.
 */
export function Toasts() {
  const [list, setList] = useState<readonly Toast[]>([]);

  useEffect(() => {
    const host = Symbol('toasts');
    const update = () => {
      setList(hosts.at(-1) === host ? toasts : []);
    };
    listeners.add(update);
    hosts = [...hosts, host];
    publish(toasts);

    return () => {
      listeners.delete(update);
      hosts = hosts.filter((h) => h !== host);
      publish(toasts);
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
