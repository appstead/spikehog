import type { Session } from '../api/session';

type HTTPS = NonNullable<Session['https']>;

/** The panel's address over HTTPS, on the host this page was opened by. */
export function httpsURL(https: HTTPS, path = '/'): string {
  const host = location.hostname.includes(':') ? `[${location.hostname}]` : location.hostname;

  return `https://${host}:${String(https.port)}${path}`;
}

export function onHTTPS(): boolean {
  return location.protocol === 'https:';
}

/** The CA's fingerprint, wrapped for narrow screens. */
export function Fingerprint({ value }: { readonly value: string }) {
  return <code class="fingerprint">{value}</code>;
}

/** Setup: the password goes over the network; HTTPS keeps it from anyone listening on the Wi-Fi. */
export function SetupHttpsNote({ https }: { readonly https: HTTPS }) {
  if (onHTTPS()) {
    return (
      <p class="field-hint">
        З’єднання зашифроване. Відбиток сертифіката spikehog (SHA-256): <Fingerprint value={https.fingerprint} />
      </p>
    );
  }

  return (
    <div class="https-note">
      <p>
        <strong>Безпечніше — через HTTPS.</strong> Пароль, який ви зараз задасте, піде мережею відкрито. Відкрийте{' '}
        <a href={httpsURL(https, location.pathname)}>{httpsURL(https)}</a>: браузер попередить про невідомий сертифікат —
        перевірте, що відбиток збігається з показаним інсталятором, і продовжуйте.
      </p>
      <Fingerprint value={https.fingerprint} />
      <p class="muted">Щоб попередження зникло, після входу встановіть сертифікат: Налаштування → HTTPS.</p>
    </div>
  );
}
