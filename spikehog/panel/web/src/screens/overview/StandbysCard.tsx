import { Server } from 'lucide-preact';

import type { StandbyInfo } from '../../api/standby';
import { t } from '../../i18n';
import { ago } from '../../lib/format';
import { Badge } from '../../ui/Badge';

/** A standby syncs every 5 minutes; three missed syncs mean it stopped. */
const staleMs = 15 * 60_000;

/** Overview → the standby spikehogs that copy this one: whether they keep up and answer DNS. */
export function StandbysCard({ standbys }: { readonly standbys: readonly StandbyInfo[] }) {
  const now = Date.now();

  return (
    <section class="card panel-card" aria-labelledby="standbys-title">
      <div class="card-head">
        <div>
          <h2 id="standbys-title">{standbys.length === 1 ? t('standbys.one') : t('standbys.many')}</h2>
          <p>{t('standbys.text')}</p>
        </div>
      </div>
      <ul class="mini-list">
        {standbys.map((s) => (
          <li key={s.address} class="mini-row">
            <span class="row-icon" aria-hidden="true">
              <Server size={16} />
            </span>
            <span class="mini-main">
              <strong>{s.name === '' ? s.address : `${s.name} · ${s.address}`}</strong>
              <span class="muted">{standbyText(s, now)}</span>
            </span>
            <Badge tone={s.dns ? 'allowed' : 'blocked'}>{s.dns ? t('standbys.dnsOk') : t('standbys.dnsDown')}</Badge>
          </li>
        ))}
      </ul>
    </section>
  );
}

function standbyText(s: StandbyInfo, now: number): string {
  if (s.versionMismatch) {
    return t('standbys.mismatch');
  }

  const when = { ago: ago(s.lastSync, now) };
  const release = s.release === '' ? '' : t('standbys.release', { release: s.release });

  return (now - s.lastSync > staleMs ? t('standbys.stale', when) : t('standbys.synced', when)) + release;
}
