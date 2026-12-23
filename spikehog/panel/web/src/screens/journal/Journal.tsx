import { Ban, Check, ChevronDown, ListChecks, Pause, Play, RotateCcw, Search } from 'lucide-preact';
import { useCallback, useEffect, useMemo, useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { allowForIoT, getDevices } from '../../api/devices';
import type { Device } from '../../api/devices';
import { getPreferences } from '../../api/preferences';
import { getQueries, getQueryCounts, statusFilters, windows } from '../../api/queries';
import type { QueryCounts, QueryEntry, QueryFilter, QueryPage, StatusFilter, Window } from '../../api/queries';
import { t, tRich } from '../../i18n';
import type { Key } from '../../i18n';
import { eventTime, num } from '../../lib/format';
import { groupTitle, outcome, outcomeLabel } from '../../lib/groups';
import type { Outcome } from '../../lib/groups';
import { navigate, queryParam, replaceQuery } from '../../lib/router';
import { nodeSuffix, useStandby } from '../../lib/standby';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import type { Tone } from '../../ui/Badge';
import { DeviceIcon, autoName } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { applyRule } from '../../ui/ruleActions';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';

/** Blocky writes the query log every 5 s; live mode asks as often. */
const livePollMs = 5000;
const searchDebounceMs = 300;
/** Live mode keeps at most this many rows, the newest; a tab left open would otherwise grow without end. */
const maxLiveRows = 500;
/** The panel's limit on the search text, in bytes (the longest DNS name). */
const maxSearchBytes = 253;

const statusLabels: Readonly<Record<StatusFilter, Key>> = {
  all: 'journal.statusAll',
  blocked: 'journal.statusBlocked',
  threats: 'journal.statusThreats',
  allowed: 'journal.statusAllowed',
};

const windowLabels: Readonly<Record<Window, Key>> = { '1h': 'journal.window1h', '24h': 'journal.window24h', '7d': 'journal.window7d' };
const windowShort: Readonly<Record<Window, Key>> = { '1h': 'journal.short1h', '24h': 'journal.short24h', '7d': 'journal.short7d' };

const pick = <T extends string>(values: readonly T[], v: string | null, fallback: T): T =>
  values.find((x) => x === v) ?? fallback;

const allQueries: QueryFilter = { status: 'all', device: null, client: null, q: '', window: '24h' };

const ipv4 = /^\d{1,3}(\.\d{1,3}){3}$/;
const ipv6 = /^[\da-f:.]+(%[\w.-]+)?$/i;

/** Looks like an IP address, as the panel requires of a client; a stale link may carry a name instead. */
function isAddress(s: string): boolean {
  if (ipv4.test(s)) {
    return s.split('.').every((part) => Number(part) <= 255);
  }

  return s.includes(':') && ipv6.test(s);
}

/** The filter a link asks for; a part the panel would refuse falls back to showing everything. */
function filterFromURL(): QueryFilter {
  const device = queryParam('device')?.trim() ?? '';
  const client = queryParam('client')?.trim() ?? '';
  const q = queryParam('q') ?? '';

  return {
    status: pick(statusFilters, queryParam('status'), 'all'),
    device: device === '' ? null : device,
    client: device === '' && isAddress(client) ? client : null,
    q: new TextEncoder().encode(q.trim().toLowerCase()).length <= maxSearchBytes ? q : '',
    window: pick(windows, queryParam('window'), '24h'),
  };
}

type List =
  | { readonly kind: 'loading' }
  | { readonly kind: 'error'; readonly error: unknown }
  /** more: an older page is on its way, asked for with the cursor next. */
  | { readonly kind: 'ok'; readonly items: readonly QueryEntry[]; readonly next: string | null; readonly more: boolean };

type Shown = Extract<List, { kind: 'ok' }>;

/** Puts a live page on top of the list, or starts over from it when the list cannot be continued. */
function mergeLive(prev: Shown, page: QueryPage): Shown {
  const top = prev.items[0]?.id ?? 0;
  const newest = page.items[0]?.id ?? 0;
  const fresh = page.items.filter((e) => e.id > top);
  // the log was cleared and its ids start over below ours, or a full page of new entries may hide a gap
  const restart = newest < top || (fresh.length === page.items.length && page.nextCursor !== null);
  if (restart) {
    return { kind: 'ok', items: page.items, next: page.nextCursor, more: false };
  }

  const items = [...fresh, ...prev.items];
  // an older page on its way continues from prev.next, so the list keeps its tail until it arrives
  const last = prev.more || items.length <= maxLiveRows ? undefined : items[maxLiveRows - 1];
  if (last === undefined) {
    return { ...prev, items };
  }

  // the cursor is exclusive (older than it), so the next page starts right after the last row kept
  return { ...prev, items: items.slice(0, maxLiveRows), next: String(last.id) };
}

export function Journal() {
  const standby = useStandby();
  const [filter, setFilter] = useState<QueryFilter>(filterFromURL);
  const [search, setSearch] = useState(filter.q);
  const [list, setList] = useState<List>({ kind: 'loading' });
  const [counts, setCounts] = useState<QueryCounts | null>(null);
  const [devices, setDevices] = useState<readonly Device[]>([]);
  const [live, setLive] = useState(true);
  const [open, setOpen] = useState<number | null>(null);
  // addresses stay hidden until the preference says otherwise, so a shared screen never flashes them
  const [hide, setHide] = useState(true);
  // every replace starts a new list and gives up the requests of the one before it
  const current = useRef(new AbortController());
  const loading = useRef(false);
  // an undo in a toast outlives the filter it was offered under
  const filterNow = useRef(filter);
  filterNow.current = filter;

  useEffect(() => {
    getDevices().then((d) => {
      setDevices(d.devices);
    }, () => undefined);
    getPreferences().then((p) => {
      setHide(p.hideAddresses);
    }, () => undefined);
  }, []);

  // a device may use several addresses; the journal names each of them
  const byIP = useMemo(() => {
    const m = new Map<string, Device>();
    for (const d of devices) {
      for (const a of d.addresses) {
        m.set(a, d);
      }
    }

    return m;
  }, [devices]);

  const load = useCallback(async (f: QueryFilter, mode: 'replace' | 'live') => {
    if (mode === 'replace') {
      current.current.abort();
      current.current = new AbortController();
    } else if (loading.current) {
      return; // on a slow server a tick that replaced the request before it would leave no answer to show
    }
    const { signal } = current.current;
    loading.current = true;
    try {
      const [page, c] = await Promise.all([getQueries(f, { signal }), getQueryCounts(f, { signal })]);
      if (signal.aborted) {
        return;
      }
      loading.current = false;
      setCounts(c);
      setList((prev) =>
        mode === 'live' && prev.kind === 'ok'
          ? mergeLive(prev, page)
          : { kind: 'ok', items: page.items, next: page.nextCursor, more: false },
      );
    } catch (error) {
      if (signal.aborted) {
        return;
      }
      loading.current = false;
      if (mode === 'replace') {
        setList({ kind: 'error', error });
      }
    }
  }, []);

  useEffect(
    () => () => {
      current.current.abort();
    },
    [],
  );

  useEffect(() => {
    replaceQuery({
      status: filter.status === 'all' ? null : filter.status,
      device: filter.device,
      client: filter.client,
      q: filter.q,
      window: filter.window === '24h' ? null : filter.window,
    });
    setList({ kind: 'loading' });
    setOpen(null);
    void load(filter, 'replace');
  }, [filter, load]);

  // a reload may leave the open row out; live mode must not wait for a row nobody sees
  useEffect(() => {
    if (open !== null && list.kind === 'ok' && !list.items.some((e) => e.id === open)) {
      setOpen(null);
    }
  }, [open, list]);

  // an open row holds the list still: new entries would push it, and its buttons, down the page
  const following = live && open === null;

  useEffect(() => {
    if (!following) {
      return undefined;
    }
    const timer = setInterval(() => void load(filter, 'live'), livePollMs);

    return () => {
      clearInterval(timer);
    };
  }, [following, filter, load]);

  useEffect(() => {
    if (search === filter.q) {
      return undefined;
    }
    const timer = setTimeout(() => {
      setFilter((f) => ({ ...f, q: search }));
    }, searchDebounceMs);

    return () => {
      clearTimeout(timer);
    };
  }, [search, filter.q]);

  // live ticks may land while the older page loads: each answer is applied to the latest list
  const loadMore = async () => {
    if (list.kind !== 'ok' || list.next === null || list.more) {
      return;
    }
    const cursor = list.next;
    const { signal } = current.current;
    setList({ ...list, more: true });
    const ours = (prev: List): prev is Shown => !signal.aborted && prev.kind === 'ok' && prev.next === cursor;
    try {
      const page = await getQueries(filter, { cursor, signal });
      setList((prev) => (ours(prev) ? { ...prev, items: [...prev.items, ...page.items], next: page.nextCursor, more: false } : prev));
    } catch (error) {
      if (!signal.aborted) {
        setList((prev) => (ours(prev) ? { ...prev, more: false } : prev));
        showToast({ tone: 'error', text: errorText(error) });
      }
    }
  };

  const update = (patch: Partial<QueryFilter>) => {
    setFilter((f) => ({ ...f, ...patch }));
  };

  const resetFilter = () => {
    setSearch('');
    setFilter(allQueries);
  };

  const total = counts === null ? null : counts[filter.status];
  // rows re-render with every live tick, which keeps "today" and "вчора" current
  const now = Date.now();
  const deviceOptions = devices.filter((d) => d.queriesDay > 0 || d.name !== null || d.id === filter.device);
  const label = (d: Device) => d.name ?? autoName(d) ?? (hide ? t('journal.unnamed') : d.ip);
  const clientLabel = (ip: string) => {
    const d = byIP.get(ip);
    if (hide) {
      return d === undefined ? t('journal.chosenDevice') : label(d);
    }

    return d === undefined || label(d) === ip ? ip : `${label(d)} · ${ip}`;
  };

  return (
    <>
      <PageHeader title={t('journal.title')} subtitle={t('journal.subtitle', { node: nodeSuffix(standby) })} />

      <div class="filters">
        <label class="input search-input">
          <Search size={16} aria-hidden="true" />
          <input
            type="search"
            placeholder={t('journal.searchPlaceholder')}
            aria-label={t('journal.search')}
            value={search}
            maxLength={253}
            onInput={(e) => {
              setSearch(e.currentTarget.value);
            }}
          />
        </label>
        <Segmented
          label={t('journal.result')}
          value={filter.status}
          options={statusFilters.map((s) => ({ value: s, label: t(statusLabels[s]), count: counts?.[s] ?? null }))}
          onChange={(status) => {
            update({ status });
          }}
        />
        <label class="select">
          <span class="sr-only">{t('journal.device')}</span>
          <select
            value={filter.device ?? filter.client ?? ''}
            onChange={(e) => {
              const v = e.currentTarget.value;
              // the one option that is an address is the client the link came with
              update(v === filter.client ? { client: v } : { device: v === '' ? null : v, client: null });
            }}
          >
            <option value="">{t('journal.allDevices')}</option>
            {filter.client !== null && <option value={filter.client}>{clientLabel(filter.client)}</option>}
            {filter.device !== null && !deviceOptions.some((d) => d.id === filter.device) && (
              <option value={filter.device}>{t('journal.chosenDevice')}</option>
            )}
            {deviceOptions.map((d) => (
              <option key={d.id} value={d.id}>
                {label(d)}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <label class="select">
          <span class="sr-only">{t('journal.window')}</span>
          <select
            value={filter.window}
            onChange={(e) => {
              update({ window: pick(windows, e.currentTarget.value, '24h') });
            }}
          >
            {windows.map((w) => (
              <option key={w} value={w}>
                {t(windowLabels[w])}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <span class="filters-end">
          <span class={following ? 'status-pill status-pill-on' : 'status-pill status-pill-idle'}>
            {following ? t('journal.live') : live ? t('journal.waiting') : t('journal.stopped')}
          </span>
          <button
            type="button"
            class="icon-button icon-button-bordered"
            aria-label={live ? t('journal.stopLive') : t('journal.startLive')}
            aria-pressed={!live}
            onClick={() => {
              setLive(!live);
            }}
          >
            {live ? <Pause size={16} /> : <Play size={16} />}
          </button>
        </span>
      </div>

      <section class="card journal">
        {list.kind === 'loading' && (
          <div class="journal-pad">
            <Skeleton height={320} />
          </div>
        )}
        {list.kind === 'error' && (
          <div class="journal-pad">
            {list.error instanceof ApiError && list.error.code === 'querylog_unavailable' ? (
              <Alert tone="error">{t('journal.unreadable')}</Alert>
            ) : list.error instanceof ApiError && list.error.code === 'bad_filter' ? (
              <div class="load-error">
                <Alert tone="error">{t('journal.badFilter')}</Alert>
                <button type="button" class="button button-secondary" onClick={resetFilter}>
                  <RotateCcw size={16} aria-hidden="true" />
                  {t('journal.resetFilters')}
                </button>
              </div>
            ) : (
              <LoadError text={errorText(list.error)} onRetry={() => void load(filter, 'replace')} />
            )}
          </div>
        )}
        {list.kind === 'ok' && list.items.length === 0 && <EmptyJournal filter={filter} />}
        {list.kind === 'ok' && list.items.length > 0 && (
          <>
            <table class="journal-table">
              <thead>
                <tr>
                  <th scope="col">{t('journal.time')}</th>
                  <th scope="col">{t('journal.device')}</th>
                  <th scope="col">{t('journal.domain')}</th>
                  <th scope="col" class="col-type">{t('journal.type')}</th>
                  <th scope="col">{t('journal.result')}</th>
                  <th scope="col" class="col-ms"><span class="sr-only">{t('journal.responseTime')}</span></th>
                </tr>
              </thead>
              <tbody>
                {list.items.map((e) => (
                  <Row
                    key={e.id}
                    entry={e}
                    now={now}
                    device={byIP.get(e.clientIp) ?? null}
                    hide={hide}
                    open={open === e.id}
                    onToggle={() => {
                      setOpen(open === e.id ? null : e.id);
                    }}
                    onChanged={() => void load(filterNow.current, 'replace')}
                  />
                ))}
              </tbody>
            </table>
            <div class="journal-foot">
              <span class="muted">
                {total === null
                  ? t('journal.shown', { n: num(list.items.length), window: t(windowShort[filter.window]) })
                  : t('journal.shownOf', { n: num(list.items.length), total: num(total), window: t(windowShort[filter.window]) })}
              </span>
              {list.next !== null && (
                <button type="button" class="button button-secondary button-small" disabled={list.more} onClick={() => void loadMore()}>
                  {t('journal.more')}
                </button>
              )}
            </div>
          </>
        )}
      </section>
    </>
  );
}

const tones: Readonly<Record<Outcome['kind'], Tone>> = {
  allowed: 'allowed',
  cached: 'cached',
  safesearch: 'brand',
  threat: 'warning',
  blocked: 'blocked',
};

/** Blocky names a client by its address when it knows no other name, so that name hides too. */
function deviceName(e: QueryEntry, device: Device | null, hide: boolean): string {
  const name = e.deviceName ?? (device === null ? null : autoName(device)) ?? e.clientName;
  if (!hide) {
    return name ?? e.clientIp;
  }

  return name !== null && name !== e.clientIp ? name : t('journal.unnamed');
}

type RowProps = {
  readonly entry: QueryEntry;
  /** Epoch ms, to tell today's rows from older ones. */
  readonly now: number;
  readonly device: Device | null;
  /** Show no IP address: the name, or "unnamed device". */
  readonly hide: boolean;
  readonly open: boolean;
  readonly onToggle: () => void;
  readonly onChanged: () => void;
};

function Row({ entry: e, now, device, hide, open, onToggle, onChanged }: RowProps) {
  const o = outcome(e);
  const when = eventTime(e.time, now);
  const name = deviceName(e, device, hide);
  const blocked = e.status === 'blocked';
  const detailsId = `query-${String(e.id)}`;

  return (
    <>
      <tr class={open ? 'journal-row journal-row-open' : 'journal-row'} onClick={onToggle}>
        <td class="mono muted col-time">
          <time dateTime={new Date(e.time).toISOString()} title={when.full}>
            {when.short}
          </time>
        </td>
        <td class="col-device">
          <span class="journal-device">
            <DeviceIcon kind={device?.kind ?? null} size={14} />
            <span title={hide ? undefined : e.clientIp}>{name}</span>
          </span>
        </td>
        <td class="col-domain">
          <button
            type="button"
            class={blocked ? 'domain-button mono domain-blocked' : 'domain-button mono'}
            aria-expanded={open}
            aria-controls={detailsId}
            onClick={(ev) => {
              ev.stopPropagation();
              onToggle();
            }}
          >
            {e.domain}
          </button>
        </td>
        <td class="mono muted col-type">{e.type}</td>
        <td class="col-result">
          <Badge tone={tones[o.kind]}>
            {blocked ? <Ban size={12} aria-hidden="true" /> : <Check size={12} aria-hidden="true" />}
            {outcomeLabel(o)}
          </Badge>
        </td>
        <td class="mono muted col-ms">{blocked ? '—' : t('journal.ms', { n: num(e.durationMs) })}</td>
      </tr>
      {open && (
        <tr class="journal-details" id={detailsId}>
          <td colSpan={6}>
            <Details entry={e} deviceName={name} hide={hide} onChanged={onChanged} />
          </td>
        </tr>
      )}
    </>
  );
}

type DetailsProps = {
  readonly entry: QueryEntry;
  readonly deviceName: string;
  readonly hide: boolean;
  readonly onChanged: () => void;
};

function Details({ entry: e, deviceName, hide, onChanged }: DetailsProps) {
  const who = hide ? t('journal.who', { name: deviceName }) : t('journal.whoIp', { name: deviceName, ip: e.clientIp });
  const [busy, setBusy] = useState(false);
  const blocked = e.status === 'blocked';
  const threat = outcome(e).kind === 'threat';
  // the network's allow rules do not widen an iot device's list: only its own list does
  const iot = blocked && e.blockedBy.some((m) => m.list === 'iot');
  const nrd = blocked && e.blockedBy.some((m) => m.list === 'nrd');

  const act = async () => {
    setBusy(true);
    await applyRule(e.domain, blocked ? 'allow' : 'block', onChanged);
    setBusy(false);
  };

  const allowHere = async () => {
    setBusy(true);
    try {
      const applied = await allowForIoT(e.clientIp, e.domain);
      showToast({
        tone: 'success',
        text: applied ? t('journal.addedToList', { domain: e.domain, who }) : t('journal.savedPending'),
      });
      onChanged();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div class="details">
      <div class="details-why">
        <h3 class="overline">{blocked ? t('journal.whyBlocked') : t('journal.answer')}</h3>
        {blocked && e.blockedBy.length > 0 ? (
          e.blockedBy.map((m) => (
            <div key={`${m.list}:${m.rule ?? ''}`} class="why-card">
              <span class="row-icon row-icon-blocked" aria-hidden="true">
                <ListChecks size={16} />
              </span>
              <span>
                {tRich('journal.rule', { rule: <strong class="mono">{m.rule ?? e.domain}</strong> })}
                <span class="muted">{t('journal.fromList', { list: groupTitle(m.list) })}</span>
              </span>
            </div>
          ))
        ) : (
          <p class="muted mono">{e.reason}</p>
        )}
        <p class="muted details-extra">
          {t('journal.type')}: {e.type}
          {!blocked && ` · ${t('journal.responseTime')}: ${t('journal.ms', { n: num(e.durationMs) })}`}
        </p>
        <p class="muted">
          {iot
            ? t('journal.iotHint', { who })
            : threat
            ? t('journal.threatHint')
            : nrd
            ? t('journal.nrdHint')
            : blocked
            ? t('journal.blockedHint')
            : t('journal.allowedHint', { who })}
        </p>
      </div>
      <div class="details-actions">
        <h3 class="overline">{t('journal.whatToDo')}</h3>
        {iot ? (
          <button type="button" class="button button-primary" disabled={busy} onClick={() => void allowHere()}>
            <Check size={16} aria-hidden="true" />
            {t('journal.allowHere')}
          </button>
        ) : (
          <button
            type="button"
            class={threat ? 'button button-secondary' : blocked ? 'button button-primary' : 'button button-danger'}
            disabled={busy}
            onClick={() => void act()}
          >
            {blocked ? <Check size={16} aria-hidden="true" /> : <Ban size={16} aria-hidden="true" />}
            {blocked ? t('journal.allowAll') : t('journal.blockAll')}
          </button>
        )}
        {blocked && (
          <button
            type="button"
            class="button button-ghost"
            onClick={() => {
              navigate('lists', { check: e.domain, ip: e.clientIp });
            }}
          >
            <Search size={16} aria-hidden="true" />
            {t('journal.checkNow')}
          </button>
        )}
      </div>
    </div>
  );
}

function EmptyJournal({ filter }: { readonly filter: QueryFilter }) {
  const filtered = filter.status !== 'all' || filter.device !== null || filter.client !== null || filter.q.trim() !== '';

  return (
    <div class="empty">
      <strong>{filtered ? t('journal.nothingFound') : t('journal.empty')}</strong>
      <p>
        {filtered
          ? t('journal.nothingFoundText')
          : t('journal.emptyText')}
      </p>
    </div>
  );
}
