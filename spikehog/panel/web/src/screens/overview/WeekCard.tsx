import { getReport } from '../../api/report';
import type { ReportDevice, WeeklyReport } from '../../api/report';
import { t } from '../../i18n';
import { num, percent, shortDate } from '../../lib/format';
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
          <h2 id="week-title">{t('week.title')}</h2>
          <p>
            {state.kind === 'ok'
              ? t('week.range', { from: shortDate(state.data.to - 7 * 24 * 3600_000), to: shortDate(state.data.to), node })
              : t('week.last7', { node })}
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
            ? t('week.empty')
            : t('week.partial', { from: shortDate(r.from) })}
        </Alert>
      )}
      <dl class="week-stats">
        <div>
          <dt>{t('week.queries')}</dt>
          <dd>{num(r.queries)}</dd>
        </div>
        <div>
          <dt>{t('week.blocked')}</dt>
          <dd>
            {num(r.blocked)} <span class="muted">{percent(r.blocked, r.queries)}</span>
          </dd>
        </div>
        <div>
          <dt>{t('week.threats')}</dt>
          <dd>{num(r.threats)}</dd>
        </div>
        <div>
          <dt>{t('week.newDevices')}</dt>
          <dd>{num(r.newDeviceCount)}</dd>
        </div>
      </dl>
      {r.threatDevices.length > 0 && (
        <p class="setting-text">
          {t('week.threatDevices', { list: r.threatDevices.map((d) => `${label(d)} (${num(d.count)})`).join(', ') })}
        </p>
      )}
      {r.newDevices.length > 0 && (
        <p class="setting-text">
          {t('week.newDeviceList', { count: r.newDeviceCount, list: r.newDevices.map(label).join(', ') })}
          {r.newDeviceCount > r.newDevices.length && t('week.andMore', { n: num(r.newDeviceCount - r.newDevices.length) })}.
        </p>
      )}
      {r.topBlocked.length > 0 && (
        <p class="setting-text">
          {t('week.topBlocked', { list: r.topBlocked.map((d) => `${d.domain} (${num(d.queries)})`).join(', ') })}
        </p>
      )}
      {r.anomalies > 0 && (
        <p class="setting-text">
          {t('week.anomalies', { count: r.anomalies, n: num(r.anomalies) })}
        </p>
      )}
    </>
  );
}

function label(d: ReportDevice): string {
  return d.name ?? d.ip;
}
