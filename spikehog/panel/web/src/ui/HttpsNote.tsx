import type { Session } from '../api/session';
import { t, tRich } from '../i18n';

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
        {tRich('https.encrypted', { fingerprint: <Fingerprint value={https.fingerprint} /> })}
      </p>
    );
  }

  return (
    <div class="https-note">
      <p>
        <strong>{t('https.saferTitle')}</strong>{' '}
        {tRich('https.saferText', { link: <a href={httpsURL(https, location.pathname)}>{httpsURL(https)}</a> })}
      </p>
      <Fingerprint value={https.fingerprint} />
      <p class="muted">{t('https.installCa')}</p>
    </div>
  );
}
