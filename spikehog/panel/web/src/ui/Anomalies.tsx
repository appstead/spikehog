import { Activity, ChevronRight } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { dismissAnomaly, unmuteAnomalies } from '../api/anomalies';
import type { Anomaly, Anomalies } from '../api/anomalies';
import { ago, num } from '../lib/format';
import { plural } from '../lib/plural';
import { navigate } from '../lib/router';
import { errorText } from './errors';
import { showToast } from './toast';

export function anomalyTitle(a: Anomaly): string {
  switch (a.kind) {
    case 'dga':
      return 'Шукає сайти, яких не існує';
    case 'tunnel':
      return 'Схоже на передавання даних через DNS';
    case 'flood':
      return 'Незвично багато запитів';
  }
}

/** What was seen and what it may mean; findings are information, not a verdict. */
export function anomalyText(a: Anomaly): string {
  switch (a.kind) {
    case 'dga':
      return `${num(a.count)} ${plural(a.count, 'неіснуючий сайт', 'неіснуючі сайти', 'неіснуючих сайтів')} за 10 хвилин. Так поводиться шкідлива програма, що шукає свій сервер. Буває й після збою мережі чи в зламаного застосунку.`;
    case 'tunnel':
      return `${num(a.count)} довгих випадкових імен до ${a.domain ?? 'одного сайту'} за 10 хвилин. Так через DNS можуть виносити дані; так само працюють деякі антивіруси й VPN.`;
    case 'flood':
      return `${num(a.count)} запитів за 10 хвилин, а зазвичай близько ${num(a.baseline ?? 0)}. Буває під час великого оновлення, але й при зараженні.`;
  }
}

interface ListProps {
  readonly data: Anomalies;
  readonly onChanged: () => void;
  /** Names the device in each row (the overview); a device card leaves it out. */
  readonly showDevice: boolean;
}

/** Findings with what to do about them: the device's journal, hide, or hide and stop showing this kind. */
export function AnomalyList({ data, onChanged, showDevice }: ListProps) {
  const [busy, setBusy] = useState(false);

  const run = async (action: () => Promise<void>, done: string) => {
    setBusy(true);
    try {
      await action();
      showToast({ tone: 'success', text: done });
      onChanged();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div class="anomalies">
      <ul class="anomaly-list">
        {data.items.map((a) => (
          <li key={a.id} class="anomaly">
            <span class="row-icon row-icon-warning" aria-hidden="true">
              <Activity size={16} />
            </span>
            <div class="anomaly-body">
              <strong>
                {showDevice && `${a.name ?? a.ip} · `}
                {anomalyTitle(a)}
              </strong>
              <p class="muted">{anomalyText(a)}</p>
              {a.examples.length > 0 && <p class="mono muted anomaly-examples">{a.examples.join(' · ')}</p>}
              <span class="muted">{ago(a.last, Date.now())}</span>
              <div class="anomaly-actions">
                <button
                  type="button"
                  class="link-button"
                  onClick={() => {
                    navigate('journal', { client: a.ip });
                  }}
                >
                  Журнал пристрою
                  <ChevronRight size={16} aria-hidden="true" />
                </button>
                <button
                  type="button"
                  class="button button-secondary button-small"
                  disabled={busy}
                  onClick={() => void run(() => dismissAnomaly(a.id, false), 'Приховано.')}
                >
                  Приховати
                </button>
                <button
                  type="button"
                  class="button button-secondary button-small"
                  disabled={busy}
                  onClick={() => void run(() => dismissAnomaly(a.id, true), 'Більше не показуватимемо таке для цього пристрою.')}
                >
                  Це нормально
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>
      {showDevice && data.muted > 0 && (
        <p class="muted">
          {`Приглушено: ${num(data.muted)}. `}
          <button type="button" class="link-button" disabled={busy} onClick={() => void run(unmuteAnomalies, 'Знову показуватимемо все.')}>
            Показувати знову
          </button>
        </p>
      )}
    </div>
  );
}
