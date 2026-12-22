import { Activity, ChevronRight } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { dismissAnomaly, unmuteAnomalies } from '../api/anomalies';
import type { Anomaly, Anomalies } from '../api/anomalies';
import { ago, num } from '../lib/format';
import { t } from '../i18n';
import { navigate } from '../lib/router';
import { errorText } from './errors';
import { showToast } from './toast';

export function anomalyTitle(a: Anomaly): string {
  switch (a.kind) {
    case 'dga':
      return t('anomaly.dga');
    case 'tunnel':
      return t('anomaly.tunnel');
    case 'flood':
      return t('anomaly.flood');
  }
}

/** What was seen and what it may mean; findings are information, not a verdict. */
export function anomalyText(a: Anomaly): string {
  switch (a.kind) {
    case 'dga':
      return t('anomaly.dgaText', { count: a.count, n: num(a.count) });
    case 'tunnel':
      return t('anomaly.tunnelText', { n: num(a.count), domain: a.domain ?? t('anomaly.oneSite') });
    case 'flood':
      return t('anomaly.floodText', { n: num(a.count), usual: num(a.baseline ?? 0) });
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
                    navigate('journal', a.device === null ? { client: a.ip } : { device: a.device });
                  }}
                >
                  {t('anomaly.journal')}
                  <ChevronRight size={16} aria-hidden="true" />
                </button>
                <button
                  type="button"
                  class="button button-secondary button-small"
                  disabled={busy}
                  onClick={() => void run(() => dismissAnomaly(a.id, false), t('anomaly.hidden'))}
                >
                  {t('anomaly.hide')}
                </button>
                <button
                  type="button"
                  class="button button-secondary button-small"
                  disabled={busy}
                  onClick={() => void run(() => dismissAnomaly(a.id, true), t('anomaly.muted'))}
                >
                  {t('anomaly.normal')}
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>
      {showDevice && data.muted > 0 && (
        <p class="muted">
          {t('anomaly.mutedCount', { n: num(data.muted) })}
          <button type="button" class="link-button" disabled={busy} onClick={() => void run(unmuteAnomalies, t('anomaly.unmuted'))}>
            {t('anomaly.unmute')}
          </button>
        </p>
      )}
    </div>
  );
}
