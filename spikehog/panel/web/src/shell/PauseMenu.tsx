import { ChevronDown, Pause, Play, RefreshCw } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { pause, resume } from '../api/status';
import type { ProtectionStatus } from '../api/status';
import { t } from '../i18n';
import { errorText } from '../ui/errors';
import { showToast } from '../ui/toast';
import { refreshStatus, showStatus, useProtectionStatus } from './protectionStatus';

const choices: readonly number[] = [5, 30, 60, 8 * 60];

/** A pause's length as the menu says it: "5 minutes", "1 hour". */
const span = (minutes: number): string =>
  minutes % 60 === 0 ? t('duration.hours', { count: minutes / 60 }) : t('duration.minutes', { count: minutes });

/** The page header's status pill and pause menu; the sidebar card shows the same status. */
export function PauseMenu() {
  const state = useProtectionStatus();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) {
      return undefined;
    }
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !root.current?.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    addEventListener('keydown', close);
    addEventListener('mousedown', close);

    return () => {
      removeEventListener('keydown', close);
      removeEventListener('mousedown', close);
    };
  }, [open]);

  const run = async (action: () => Promise<ProtectionStatus>, done: string) => {
    setOpen(false);
    setBusy(true);
    try {
      showStatus(await action());
      showToast({ tone: 'info', text: done });
    } catch (err) {
      // a lost session already sends the app to login, which says so itself
      if (!(err instanceof ApiError && err.code === 'unauthorized')) {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
    }
  };

  // on a phone this is the only view of the status, so an unknown one still shows, with a way to ask again
  if (state.kind === 'loading') {
    return (
      <div class="pause-menu" aria-busy="true">
        <span class="status-pill status-pill-idle">{t('pause.checking')}</span>
      </div>
    );
  }

  if (state.kind === 'error') {
    return (
      <div class="pause-menu">
        <span class="status-pill status-pill-idle" title={errorText(state.error)}>
          {t('protection.unknown')}
        </span>
        <button type="button" class="button button-secondary" onClick={refreshStatus}>
          <RefreshCw size={16} aria-hidden="true" />
          {t('pause.check')}
        </button>
      </div>
    );
  }

  const { status } = state;

  if (!status.enabled) {
    return (
      <div class="pause-menu">
        <span class="status-pill status-pill-paused">{t('protection.paused')}</span>
        <button type="button" class="button button-secondary" disabled={busy} onClick={() => void run(resume, t('pause.resumed'))}>
          <Play size={16} aria-hidden="true" />
          {t('pause.resume')}
        </button>
      </div>
    );
  }

  return (
    <div class="pause-menu" ref={root}>
      <span class="status-pill status-pill-on">{t('protection.on')}</span>
      <button
        type="button"
        class="button button-secondary"
        aria-haspopup="menu"
        aria-expanded={open}
        disabled={busy}
        onClick={() => {
          setOpen(!open);
        }}
      >
        <Pause size={16} aria-hidden="true" />
        {t('pause.button')}
        <ChevronDown size={16} aria-hidden="true" />
      </button>
      {open && (
        <ul class="menu" role="menu" aria-label={t('pause.menu')}>
          {choices.map((minutes) => (
            <li key={minutes} role="none">
              <button
                type="button"
                role="menuitem"
                onClick={() => void run(() => pause(minutes), t('pause.done', { span: span(minutes) }))}
              >
                {t('pause.item', { span: span(minutes) })}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
