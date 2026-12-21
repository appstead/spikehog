import { Download, Lock } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { changePreferences, getPreferences } from '../../api/preferences';
import type { Preferences } from '../../api/preferences';
import { getSession } from '../../api/session';
import { useCommands } from '../../lib/platform';
import { useLoad } from '../../lib/useLoad';
import { errorText } from '../../ui/errors';
import { Fingerprint, httpsURL, onHTTPS } from '../../ui/HttpsNote';
import { Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

/** Settings → HTTPS: trust the panel's certificate on each device, then keep to HTTPS. */
export function HttpsCard() {
  const [session] = useLoad(getSession);
  const [prefs, , replace] = useLoad(getPreferences);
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
        <p>Шифроване з’єднання з панеллю</p>
      </div>
    </div>
  );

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
        <p class="muted">HTTPS вимкнено на сервері (SPIKEHOG_PANEL_TLS_LISTEN=off).</p>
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
        {secure ? 'Ця сторінка відкрита через HTTPS.' : 'Ця сторінка відкрита через звичайний HTTP: пароль іде мережею відкрито.'}
      </p>
      <p class="setting-text">
        spikehog має власний сертифікат. Щоб браузер йому довіряв, встановіть його на кожному пристрої, з якого відкриваєте
        панель. Перед цим звірте відбиток (SHA-256) — його показав і інсталятор:
      </p>
      <Fingerprint value={https.fingerprint} />
      <div class="https-actions">
        <a class="button button-secondary button-small" href="/api/tls/ca.crt" download="spikehog-ca.crt">
          <Download size={16} aria-hidden="true" />
          Завантажити сертифікат
        </a>
        {!secure && (
          <a class="button button-primary button-small" href={httpsURL(https, location.pathname)}>
            Відкрити через HTTPS
          </a>
        )}
      </div>
      <details class="https-guide">
        <summary>Як встановити сертифікат</summary>
        <dl>
          <dt>iPhone, iPad</dt>
          <dd>
            Завантажте сертифікат у Safari й дозвольте профіль. Далі Параметри → Загальні → VPN і керування пристроєм →
            «spikehog local CA» → Інсталювати. Потім Параметри → Загальні → Про пристрій → Довіра сертифікатам → увімкніть
            spikehog.
          </dd>
          <dt>Android</dt>
          <dd>
            Налаштування → Безпека → Шифрування й облікові дані → Встановити сертифікат → Сертифікат ЦС → виберіть
            завантажений файл. Назви пунктів різняться між виробниками; пошук у налаштуваннях за словом «сертифікат»
            знаходить його.
          </dd>
          <dt>Windows</dt>
          <dd>Відкрийте файл → Інсталювати сертифікат → Локальний комп’ютер → Довірені кореневі центри сертифікації.</dd>
          <dt>macOS</dt>
          <dd>Відкрийте файл у «Зв’язці ключів» (зв’язка System), двічі клацніть «spikehog local CA» → Довіра → Завжди довіряти.</dd>
          <dt>Firefox</dt>
          <dd>Має власне сховище: Налаштування → Приватність і захист → Сертифікати → Переглянути сертифікати → Центри сертифікації → Імпортувати.</dd>
        </dl>
        <p class="muted">
          Цей сертифікат може підписувати лише локальні імена (.local, .lan, назву цієї машини) і приватні адреси, тож
          довіра до нього не відкриває шлях до чужих сайтів.
        </p>
      </details>
      <SettingRow
        title="Лише HTTPS"
        text={
          secure
            ? 'Звичайний HTTP перенаправлятиме сюди. Увімкніть, коли HTTPS працює на всіх ваших пристроях.'
            : 'Увімкнути можна зі сторінки, відкритої через HTTPS: так видно, що цей браузер довіряє сертифікату.'
        }
      >
        <Toggle
          label="Лише HTTPS"
          on={httpsOnly}
          disabled={busy || (!secure && !httpsOnly)}
          onChange={(on) =>
            void change(on ? { httpsOnly: true } : { httpsOnly: false, hsts: false }, on ? 'Тепер лише HTTPS.' : 'HTTP знову працює.')
          }
        />
      </SettingRow>
      <SettingRow
        title="HSTS"
        text="Браузери рік не відкриватимуть панель через HTTP, навіть якщо ввести http://. Якщо сертифікат зламається, доступ з цього браузера пропаде, тож вмикайте, лише коли HTTPS давно працює без проблем."
      >
        <Toggle
          label="HSTS"
          on={hsts}
          disabled={busy || (!hsts && (!secure || !httpsOnly))}
          onChange={(on) => void change({ hsts: on }, on ? 'HSTS увімкнено.' : 'HSTS вимкнено.')}
        />
      </SettingRow>
      <p class="setting-text">
        Якщо HTTPS перестане працювати, на сервері виконайте <code>{commands.allowHTTP}</code> — панель знову відкриється
        через HTTP.
      </p>
    </section>
  );
}
