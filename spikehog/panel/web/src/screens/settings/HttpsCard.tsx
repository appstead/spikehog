import { Download, Lock } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { changePreferences, getPreferences } from '../../api/preferences';
import type { Preferences } from '../../api/preferences';
import { getSession } from '../../api/session';
import { t, tRich } from '../../i18n';
import { useCommands } from '../../lib/platform';
import { useLoad } from '../../lib/useLoad';
import { errorText } from '../../ui/errors';
import { Fingerprint, httpsURL, onHTTPS } from '../../ui/HttpsNote';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

/** Settings → HTTPS: trust the panel's certificate on each device, then keep to HTTPS. */
export function HttpsCard() {
  const [session, reloadSession] = useLoad(getSession);
  const [prefs, reloadPrefs, replace] = useLoad(getPreferences);
  const [busy, setBusy] = useState(false);
  const commands = useCommands();

  const change = async (next: Partial<Preferences>, done: string) => {
    setBusy(true);
    try {
      replace(await changePreferences(next));
      showToast({ tone: 'success', text: done });
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  const head = (
    <div class="card-head">
      <div>
        <h2 id="https-title">HTTPS</h2>
        <p>{t('httpsCard.text')}</p>
      </div>
    </div>
  );

  const failed = session.kind === 'error' ? session : prefs.kind === 'error' ? prefs : null;
  if (failed !== null) {
    return (
      <section class="card panel-card" aria-labelledby="https-title">
        {head}
        <LoadError
          text={errorText(failed.error)}
          onRetry={() => {
            reloadSession();
            reloadPrefs();
          }}
        />
      </section>
    );
  }

  if (session.kind !== 'ok' || prefs.kind !== 'ok') {
    return (
      <section class="card panel-card" aria-labelledby="https-title">
        {head}
        <Skeleton height={160} />
      </section>
    );
  }

  const https = session.data.https;
  if (https === null) {
    return (
      <section class="card panel-card" aria-labelledby="https-title">
        {head}
        <p class="muted">{t('httpsCard.off')}</p>
      </section>
    );
  }

  const secure = onHTTPS();
  const { httpsOnly, hsts } = prefs.data;

  return (
    <section class="card panel-card" aria-labelledby="https-title">
      {head}
      <p class={secure ? 'https-state https-state-on' : 'https-state'}>
        <Lock size={16} aria-hidden="true" />
        {secure ? t('httpsCard.secure') : t('httpsCard.plain')}
      </p>
      <p class="setting-text">
        {t('httpsCard.install')}
      </p>
      <Fingerprint value={https.fingerprint} />
      <div class="https-actions">
        <a class="button button-secondary button-small" href="/api/tls/ca.crt" download="spikehog-ca.crt">
          <Download size={16} aria-hidden="true" />
          {t('httpsCard.download')}
        </a>
        {!secure && (
          <a class="button button-primary button-small" href={httpsURL(https, location.pathname)}>
            {t('httpsCard.open')}
          </a>
        )}
      </div>
      <details class="https-guide">
        <summary>{t('httpsCard.how')}</summary>
        <dl>
          <dt>iPhone, iPad</dt>
          <dd>
            {t('httpsCard.ios')}
          </dd>
          <dt>Android</dt>
          <dd>
            {t('httpsCard.android')}
          </dd>
          <dt>Windows</dt>
          <dd>{t('httpsCard.windows')}</dd>
          <dt>macOS</dt>
          <dd>{t('httpsCard.macos')}</dd>
          <dt>Firefox</dt>
          <dd>{t('httpsCard.firefox')}</dd>
        </dl>
        <p class="muted">
          {t('httpsCard.constraints')}
        </p>
      </details>
      <SettingRow
        title={t('httpsCard.only')}
        text={
          secure
            ? t('httpsCard.onlyText')
            : t('httpsCard.onlyPlain')
        }
      >
        <Toggle
          label={t('httpsCard.only')}
          on={httpsOnly}
          disabled={busy || (!secure && !httpsOnly)}
          onChange={(on) =>
            void change(on ? { httpsOnly: true } : { httpsOnly: false, hsts: false }, on ? t('httpsCard.onlyOn') : t('httpsCard.onlyOff'))
          }
        />
      </SettingRow>
      <SettingRow
        title="HSTS"
        text={t('httpsCard.hstsText')}
      >
        <Toggle
          label="HSTS"
          on={hsts}
          disabled={busy || (!hsts && (!secure || !httpsOnly))}
          onChange={(on) => void change({ hsts: on }, on ? t('httpsCard.hstsOn') : t('httpsCard.hstsOff'))}
        />
      </SettingRow>
      <p class="setting-text">
        {tRich('httpsCard.allowHttp', { command: <code>{commands.allowHTTP}</code> })}
      </p>
    </section>
  );
}
