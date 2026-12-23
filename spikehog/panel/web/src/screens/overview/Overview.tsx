import { Ban, Check, ChevronRight, Globe, MonitorSmartphone, ShieldAlert, ShieldCheck } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import type { LucideIcon } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { getAnomalies } from '../../api/anomalies';
import { ApiError } from '../../api/client';
import { getDevices } from '../../api/devices';
import type { Device } from '../../api/devices';
import { getLists } from '../../api/lists';
import { getQueryCounts } from '../../api/queries';
import { getSlowUpstreams, getStats } from '../../api/stats';
import { t, tRich } from '../../i18n';
import { compact, num, percent } from '../../lib/format';
import { groupTitle } from '../../lib/groups';
import { navigate } from '../../lib/router';
import type { Route } from '../../lib/router';
import { nodeSuffix, useStandby } from '../../lib/standby';
import { useInFlight } from '../../lib/useInFlight';
import { useLoad } from '../../lib/useLoad';
import type { Load } from '../../lib/useLoad';
import { PauseMenu } from '../../shell/PauseMenu';
import { Alert } from '../../ui/Alert';
import { AnomalyList } from '../../ui/Anomalies';
import { DeviceIcon, deviceTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { applyRule } from '../../ui/ruleActions';
import { ActivityChart } from './ActivityChart';
import { StandbysCard } from './StandbysCard';
import { WeekCard } from './WeekCard';

/** The overview refreshes itself this often; Blocky's statistics move by the minute. */
const pollMs = 60_000;

const lastDay = { status: 'all', device: null, client: null, q: '', window: '24h' } as const;

export function Overview() {
  const [stats, reloadStats] = useLoad(getStats, pollMs);
  const [counts] = useLoad(() => getQueryCounts(lastDay), pollMs);
  const [devices] = useLoad(getDevices, pollMs);
  const [lists] = useLoad(getLists);
  const [anomalies, reloadAnomalies] = useLoad(getAnomalies, pollMs);
  const [slow] = useLoad(getSlowUpstreams, pollMs);
  const standby = useStandby(pollMs);

  return (
    <>
      <PageHeader title={t('overview.title')} subtitle={t('overview.subtitle')}>
        <PauseMenu />
      </PageHeader>

      {slow.kind === 'ok' && slow.data[0] !== undefined && (
        <div class="slow-dns">
          <Alert tone="info">
            {tRich('overview.slowDns', { upstream: <span class="mono">{slow.data[0].upstream}</span>, ms: num(slow.data[0].p95Ms) })}
          </Alert>
          <button
            type="button"
            class="link-button"
            onClick={() => {
              navigate('settings');
            }}
          >
            {t('overview.slowDnsAction')}
            <ChevronRight size={16} aria-hidden="true" />
          </button>
        </div>
      )}

      {anomalies.kind === 'ok' && (anomalies.data.items.length > 0 || anomalies.data.muted > 0) && (
        <section class="card panel-card" aria-labelledby="anomalies-title">
          <div class="card-head">
            <div>
              <h2 id="anomalies-title">{t('overview.anomalies')}</h2>
              <p>{t('overview.anomaliesText')}</p>
            </div>
          </div>
          <AnomalyList data={anomalies.data} onChanged={reloadAnomalies} showDevice />
        </section>
      )}

      {/* the counters come from the query log, which outlives a restart; Blocky's statistics start over */}
      <div class="stat-grid">
        <StatCard title={t('overview.queriesDay')} icon={Globe} tone="brand" load={counts}>
          {(c) => (
            <>
              <strong class="stat-value">{num(c.all)}</strong>
              <span class="stat-note">
                {t('overview.perHour', { n: num(Math.round(c.all / 24)) })}
                {stats.kind === 'ok' && t('overview.fromCache', { percent: percent(stats.data.cacheHitRate, 1) })}
              </span>
            </>
          )}
        </StatCard>
        <StatCard title={t('overview.blocked')} icon={Ban} tone="blocked" load={counts}>
          {(c) => (
            <>
              <strong class="stat-value">{num(c.blocked)}</strong>
              <span class="stat-note">
                {tRich('overview.ofAll', { percent: <span class="badge badge-blocked">{percent(c.blocked, c.all)}</span> })}
              </span>
            </>
          )}
        </StatCard>
        <StatCard title={t('overview.threats')} icon={ShieldAlert} tone="warning" load={counts}>
          {(c) => (
            <>
              <strong class="stat-value">{num(c.threats)}</strong>
              <span class="stat-note">{c.threats === 0 ? t('overview.noThreats') : t('overview.threatKinds')}</span>
            </>
          )}
        </StatCard>
        <StatCard title={t('overview.activeDevices')} icon={MonitorSmartphone} tone="cached" load={devices}>
          {(d) => (
            <>
              <strong class="stat-value">{num(d.counts.online)}</strong>
              <span class="stat-note">
                {d.counts.new === 0
                  ? t('overview.allDevices', { n: num(d.counts.all) })
                  : t('overview.newDevices', { count: d.counts.new, n: num(d.counts.new) })}
              </span>
            </>
          )}
        </StatCard>
      </div>

      {stats.kind === 'error' && stats.error instanceof ApiError && stats.error.code === 'stats_disabled' ? (
        <Alert tone="info">{t('overview.statsOff')}</Alert>
      ) : (
        <div class="overview-grid">
          <section class="card panel-card">
            <CardHead title={t('overview.activity')} subtitle={t('overview.activityText')} />
            {stats.kind === 'loading' && <Skeleton height={240} />}
            {stats.kind === 'error' && <LoadError text={errorText(stats.error)} onRetry={reloadStats} />}
            {stats.kind === 'ok' && <ActivityChart points={stats.data.perHour} now={Date.now()} />}
          </section>
          <section class="card panel-card">
            <CardHead title={t('overview.topBlocked')} subtitle={t('overview.lastDay')} more={['journal', t('overview.all'), { status: 'blocked' }]} />
            {stats.kind === 'loading' && <Skeleton height={240} />}
            {stats.kind === 'ok' && <TopBlocked items={stats.data.topBlocked} onChanged={reloadStats} />}
          </section>
        </div>
      )}

      <div class="overview-grid">
        <section class="card panel-card">
          <CardHead title={t('overview.devices')} subtitle={t('overview.devicesText')} more={['devices', t('overview.everyDevice')]} />
          {devices.kind === 'loading' && <Skeleton height={180} />}
          {devices.kind === 'error' && <Alert tone="error">{errorText(devices.error)}</Alert>}
          {devices.kind === 'ok' && <TopDevices devices={devices.data.devices} />}
        </section>
        <section class="card panel-card">
          <CardHead
            title={t('overview.lists')}
            subtitle={lists.kind === 'ok' && lists.data.refreshPeriodSec > 0
              ? t('overview.listsRefresh', { hours: num(Math.round(lists.data.refreshPeriodSec / 3600)) })
              : t('overview.listsText')}
            more={['lists', t('overview.manage')]}
          />
          {lists.kind === 'loading' && <Skeleton height={180} />}
          {lists.kind === 'error' && <Alert tone="error">{errorText(lists.error)}</Alert>}
          {lists.kind === 'ok' && (
            <ul class="mini-list">
              {lists.data.groups.map((g) => (
                <li key={g.name} class="mini-row">
                  <span class={g.name === 'threats' ? 'row-icon row-icon-warning' : 'row-icon row-icon-blocked'} aria-hidden="true">
                    {g.name === 'threats' ? <ShieldAlert size={16} /> : <ShieldCheck size={16} />}
                  </span>
                  <span class="mini-main">
                    <strong>{groupTitle(g.name)}</strong>
                    <span class="muted">{t(g.everyone ? 'overview.everyDevice' : g.kids ? 'overview.kidsOnly' : 'lists.unused')}</span>
                  </span>
                  <span class="mini-count">{g.entries === null ? '—' : compact(g.entries)}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      {standby !== null && standby.standbys.length > 0 && <StandbysCard standbys={standby.standbys} />}

      <WeekCard node={nodeSuffix(standby)} />
    </>
  );
}

type StatCardProps<T> = {
  readonly title: string;
  readonly icon: LucideIcon;
  readonly tone: 'brand' | 'blocked' | 'warning' | 'cached';
  readonly load: Load<T>;
  readonly children: (data: T) => ComponentChildren;
};

function StatCard<T>({ title, icon: Icon, tone, load, children }: StatCardProps<T>) {
  return (
    <section class="card stat-card" aria-busy={load.kind === 'loading'}>
      <div class="stat-head">
        <h2>{title}</h2>
        <span class={`row-icon row-icon-${tone}`} aria-hidden="true">
          <Icon size={16} />
        </span>
      </div>
      {load.kind === 'loading' && <Skeleton height={56} />}
      {load.kind === 'error' && <span class="stat-value stat-missing">—</span>}
      {load.kind === 'ok' && children(load.data)}
    </section>
  );
}

type CardHeadProps = {
  readonly title: string;
  readonly subtitle: string;
  readonly more?: readonly [Route, string, Readonly<Record<string, string>>?];
};

function CardHead({ title, subtitle, more }: CardHeadProps) {
  return (
    <div class="card-head">
      <div>
        <h2>{title}</h2>
        <p>{subtitle}</p>
      </div>
      {more !== undefined && (
        <button
          type="button"
          class="link-button"
          onClick={() => {
            navigate(more[0], more[2] ?? {});
          }}
        >
          {more[1]}
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      )}
    </div>
  );
}

function TopBlocked({ items, onChanged }: { readonly items: readonly { name: string; count: number }[]; readonly onChanged: () => void }) {
  const [allowed, setAllowed] = useState<ReadonlySet<string>>(new Set());
  const allowing = useInFlight();

  if (items.length === 0) {
    return <p class="empty-note">{t('overview.nothingBlocked')}</p>;
  }

  return (
    <ul class="mini-list">
      {items.slice(0, 6).map((it) => (
        <li key={it.name} class="mini-row mini-row-action">
          <span class="row-icon row-icon-blocked" aria-hidden="true">
            <Ban size={16} />
          </span>
          <span class="mini-main">
            <strong class="mono">{it.name}</strong>
          </span>
          <span class="mini-count">{num(it.count)}</span>
          {allowed.has(it.name) ? (
            <span class="badge badge-allowed">{t('overview.allowed')}</span>
          ) : (
            <button
              type="button"
              class="button button-secondary button-small row-action"
              aria-label={t('overview.allowName', { name: it.name })}
              disabled={allowing.has(it.name)}
              onClick={() => {
                void allowing.run(it.name, async () => {
                  if (await applyRule(it.name, 'allow', onChanged)) {
                    setAllowed((prev) => new Set([...prev, it.name]));
                  }
                });
              }}
            >
              <Check size={14} aria-hidden="true" />
              {t('overview.allow')}
            </button>
          )}
        </li>
      ))}
    </ul>
  );
}

function TopDevices({ devices }: { readonly devices: readonly Device[] }) {
  const top = devices.slice(0, 4);
  if (top.length === 0) {
    return <p class="empty-note">{t('overview.noDevices')}</p>;
  }
  const busiest = Math.max(...top.map((d) => d.queriesDay), 1);

  return (
    <ul class="mini-list">
      {top.map((d) => (
        <li key={d.id} class="device-row">
          <DeviceIcon kind={d.kind} />
          <span class="mini-main">
            <strong>{deviceTitle(d)}</strong>
            <span class="muted mono">{d.ip}</span>
          </span>
          <span class="device-bar">
            <span class="device-bar-text">
              <span>{t('overview.queries', { count: d.queriesDay, n: num(d.queriesDay) })}</span>
              <span class={d.blockedDay / Math.max(d.queriesDay, 1) >= 0.3 ? 'text-blocked' : ''}>
                {t('overview.blockedShare', { percent: percent(d.blockedDay, d.queriesDay) })}
              </span>
            </span>
            <span class="meter" aria-hidden="true">
              <span class="meter-fill" style={{ width: `${String((d.queriesDay / busiest) * 100)}%` }} />
              <span class="meter-blocked" style={{ width: `${String((d.blockedDay / busiest) * 100)}%` }} />
            </span>
          </span>
        </li>
      ))}
    </ul>
  );
}
