import { getReport } from '../../api/report';
import type { ReportDevice, WeeklyReport } from '../../api/report';
import { num, percent, shortDate } from '../../lib/format';
import { plural } from '../../lib/plural';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';

/** Overview → the last 7 days, the same numbers the weekly report sends; node names this spikehog in a pair. */
export function WeekCard({ node }: { readonly node: string }) {
  // not polled: a week moves slowly, and the server builds it from 7 days of the journal
  const [state, reload] = useLoad(getReport);

  return (
    <section class="card panel-card" aria-labelledby="week-title">
      <div class="card-head">
        <div>
          <h2 id="week-title">Тиждень</h2>
          <p>
            {state.kind === 'ok'
              ? `${shortDate(state.data.to - 7 * 24 * 3600_000)} – ${shortDate(state.data.to)} · те саме, що в тижневому звіті${node}`
              : `Останні 7 днів${node}`}
          </p>
        </div>
      </div>
      {state.kind === 'loading' && <Skeleton height={160} />}
      {state.kind === 'error' && <LoadError text={errorText(state.error)} onRetry={reload} />}
      {state.kind === 'ok' && <Week report={state.data} />}
    </section>
  );
}

function Week({ report: r }: { readonly report: WeeklyReport }) {
  return (
    <>
      {r.partial && (
        <Alert tone="info">
          {r.from >= r.to
            ? 'Журнал поки порожній.'
            : `Журнал зберігає менше ніж тиждень, тож тут дані лише з ${shortDate(r.from)}. Скільки днів він зберігає, задається в налаштуваннях журналу.`}
        </Alert>
      )}
      <dl class="week-stats">
        <div>
          <dt>Запити</dt>
          <dd>{num(r.queries)}</dd>
        </div>
        <div>
          <dt>Заблоковано</dt>
          <dd>
            {num(r.blocked)} <span class="muted">{percent(r.blocked, r.queries)}</span>
          </dd>
        </div>
        <div>
          <dt>Загрози</dt>
          <dd>{num(r.threats)}</dd>
        </div>
        <div>
          <dt>Нові пристрої</dt>
          <dd>{num(r.newDeviceCount)}</dd>
        </div>
      </dl>
      {r.threatDevices.length > 0 && (
        <p class="setting-text">
          Загрози зупинено на: {r.threatDevices.map((d) => `${label(d)} (${num(d.count)})`).join(', ')}.
        </p>
      )}
      {r.newDevices.length > 0 && (
        <p class="setting-text">
          {plural(r.newDeviceCount, 'Новий пристрій', 'Нові пристрої', 'Нові пристрої')}: {r.newDevices.map(label).join(', ')}
          {r.newDeviceCount > r.newDevices.length && ` і ще ${num(r.newDeviceCount - r.newDevices.length)}`}.
        </p>
      )}
      {r.topBlocked.length > 0 && (
        <p class="setting-text">
          Найчастіше блокувалися: {r.topBlocked.map((d) => `${d.domain} (${num(d.queries)})`).join(', ')}.
        </p>
      )}
      {r.anomalies > 0 && (
        <p class="setting-text">
          Підозріла активність: {num(r.anomalies)} {plural(r.anomalies, 'випадок', 'випадки', 'випадків')} — список угорі сторінки.
        </p>
      )}
    </>
  );
}

function label(d: ReportDevice): string {
  return d.name ?? d.ip;
}
