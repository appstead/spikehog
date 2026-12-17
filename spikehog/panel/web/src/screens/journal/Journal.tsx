import { Ban, Check, ChevronDown, ListChecks, Pause, Play, Search } from 'lucide-preact';
import { useCallback, useEffect, useMemo, useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getDevices } from '../../api/devices';
import type { Device } from '../../api/devices';
import { getPreferences } from '../../api/preferences';
import { getQueries, getQueryCounts, statusFilters, windows } from '../../api/queries';
import type { QueryCounts, QueryEntry, QueryFilter, StatusFilter, Window } from '../../api/queries';
import { num, timeOfDay } from '../../lib/format';
import { groupTitle, outcome, outcomeLabel } from '../../lib/groups';
import type { Outcome } from '../../lib/groups';
import { queryParam, replaceQuery } from '../../lib/router';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import type { Tone } from '../../ui/Badge';
import { DeviceIcon } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { applyRule } from '../../ui/ruleActions';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';

/** Blocky writes the query log every 5 s; live mode asks as often. */
const livePollMs = 5000;
const searchDebounceMs = 300;

const statusLabels: Readonly<Record<StatusFilter, string>> = {
  all: 'Усі',
  blocked: 'Заблоковані',
  threats: 'Загрози',
  allowed: 'Дозволені',
};

const windowLabels: Readonly<Record<Window, string>> = { '1h': 'Остання година', '24h': 'Остання доба', '7d': '7 днів' };
const windowShort: Readonly<Record<Window, string>> = { '1h': 'за годину', '24h': 'за добу', '7d': 'за 7 днів' };

const pick = <T extends string>(values: readonly T[], v: string | null, fallback: T): T =>
  values.find((x) => x === v) ?? fallback;

function filterFromURL(): QueryFilter {
  return {
    status: pick(statusFilters, queryParam('status'), 'all'),
    client: queryParam('client'),
    q: queryParam('q') ?? '',
    window: pick(windows, queryParam('window'), '24h'),
  };
}

type List =
  | { readonly kind: 'loading' }
  | { readonly kind: 'error'; readonly error: unknown }
  | { readonly kind: 'ok'; readonly items: readonly QueryEntry[]; readonly next: string | null; readonly more: boolean };

export function Journal() {
  const [filter, setFilter] = useState<QueryFilter>(filterFromURL);
  const [search, setSearch] = useState(filter.q);
  const [list, setList] = useState<List>({ kind: 'loading' });
  const [counts, setCounts] = useState<QueryCounts | null>(null);
  const [devices, setDevices] = useState<readonly Device[]>([]);
  const [live, setLive] = useState(true);
  const [open, setOpen] = useState<number | null>(null);
  // addresses stay hidden until the preference says otherwise, so a shared screen never flashes them
  const [hide, setHide] = useState(true);
  const seq = useRef(0);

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
    const mine = ++seq.current;
    try {
      const [page, c] = await Promise.all([getQueries(f), getQueryCounts(f)]);
      if (mine !== seq.current) {
        return;
      }
      setCounts(c);
      setList((prev) => {
        if (mode === 'live' && prev.kind === 'ok') {
          const top = prev.items[0]?.id ?? 0;
          const fresh = page.items.filter((e) => e.id > top);
          // a full page of new entries may hide a gap: start over from the newest page
          if (fresh.length < page.items.length || page.nextCursor === null) {
            return { ...prev, items: [...fresh, ...prev.items] };
          }
        }

        return { kind: 'ok', items: page.items, next: page.nextCursor, more: false };
      });
    } catch (error) {
      if (mine === seq.current && mode === 'replace') {
        setList({ kind: 'error', error });
      }
    }
  }, []);

  useEffect(() => {
    replaceQuery({
      status: filter.status === 'all' ? null : filter.status,
      client: filter.client,
      q: filter.q,
      window: filter.window === '24h' ? null : filter.window,
    });
    setList({ kind: 'loading' });
    setOpen(null);
    void load(filter, 'replace');
  }, [filter, load]);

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

  const loadMore = async () => {
    if (list.kind !== 'ok' || list.next === null) {
      return;
    }
    setList({ ...list, more: true });
    const mine = ++seq.current;
    try {
      const page = await getQueries(filter, list.next);
      if (mine === seq.current) {
        setList({ kind: 'ok', items: [...list.items, ...page.items], next: page.nextCursor, more: false });
      }
    } catch (error) {
      if (mine === seq.current) {
        setList({ ...list, more: false });
        showToast({ tone: 'error', text: errorText(error) });
      }
    }
  };

  const update = (patch: Partial<QueryFilter>) => {
    setFilter((f) => ({ ...f, ...patch }));
  };

  const total = counts === null ? null : counts[filter.status];
  const deviceOptions = devices.filter((d) => d.queriesDay > 0 || d.name !== null);

  return (
    <>
      <PageHeader title="Журнал" subtitle="Запити з усіх пристроїв мережі" />

      <div class="filters">
        <label class="input search-input">
          <Search size={16} aria-hidden="true" />
          <input
            type="search"
            placeholder="Домен, наприклад doubleclick"
            aria-label="Пошук за доменом"
            value={search}
            maxLength={253}
            onInput={(e) => {
              setSearch(e.currentTarget.value);
            }}
          />
        </label>
        <Segmented
          label="Результат"
          value={filter.status}
          options={statusFilters.map((s) => ({ value: s, label: statusLabels[s], count: counts?.[s] ?? null }))}
          onChange={(status) => {
            update({ status });
          }}
        />
        <label class="select">
          <span class="sr-only">Пристрій</span>
          <select
            value={filter.client ?? ''}
            onChange={(e) => {
              update({ client: e.currentTarget.value === '' ? null : e.currentTarget.value });
            }}
          >
            <option value="">Усі пристрої</option>
            {filter.client !== null && !deviceOptions.some((d) => d.ip === filter.client) && (
              <option value={filter.client}>{byIP.get(filter.client)?.name ?? (hide ? 'Вибраний пристрій' : filter.client)}</option>
            )}
            {deviceOptions.map((d) => (
              <option key={d.id} value={d.ip}>
                {d.name ?? d.hostname ?? (hide ? unnamedDevice : d.ip)}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <label class="select">
          <span class="sr-only">Період</span>
          <select
            value={filter.window}
            onChange={(e) => {
              update({ window: pick(windows, e.currentTarget.value, '24h') });
            }}
          >
            {windows.map((w) => (
              <option key={w} value={w}>
                {windowLabels[w]}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <span class="filters-end">
          <span class={following ? 'status-pill status-pill-on' : 'status-pill status-pill-idle'}>
            {following ? 'Наживо' : live ? 'Чекає, поки рядок відкрито' : 'Зупинено'}
          </span>
          <button
            type="button"
            class="icon-button icon-button-bordered"
            aria-label={live ? 'Зупинити оновлення' : 'Оновлювати наживо'}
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
              <Alert tone="error">Журнал зараз не читається. Перевірте, що DNS-сервер spikehog працює, і оновіть сторінку.</Alert>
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
                  <th scope="col">Час</th>
                  <th scope="col">Пристрій</th>
                  <th scope="col">Домен</th>
                  <th scope="col" class="col-type">Тип</th>
                  <th scope="col">Результат</th>
                  <th scope="col" class="col-ms"><span class="sr-only">Час відповіді</span></th>
                </tr>
              </thead>
              <tbody>
                {list.items.map((e) => (
                  <Row
                    key={e.id}
                    entry={e}
                    device={byIP.get(e.clientIp) ?? null}
                    hide={hide}
                    open={open === e.id}
                    onToggle={() => {
                      setOpen(open === e.id ? null : e.id);
                    }}
                    onChanged={() => void load(filter, 'replace')}
                  />
                ))}
              </tbody>
            </table>
            <div class="journal-foot">
              <span class="muted">
                Показано {num(list.items.length)}
                {total === null ? '' : ` найновіших із ${num(total)}`} {windowShort[filter.window]}
              </span>
              {list.next !== null && (
                <button type="button" class="button button-secondary button-small" disabled={list.more} onClick={() => void loadMore()}>
                  Завантажити ще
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

const unnamedDevice = 'Пристрій без назви';

/** Blocky names a client by its address when it knows no other name, so that name hides too. */
function deviceName(e: QueryEntry, device: Device | null, hide: boolean): string {
  const name = e.deviceName ?? device?.hostname ?? e.clientName;
  if (!hide) {
    return name ?? e.clientIp;
  }

  return name !== null && name !== e.clientIp ? name : unnamedDevice;
}

type RowProps = {
  readonly entry: QueryEntry;
  readonly device: Device | null;
  /** Show no IP address: the name, or unnamedDevice. */
  readonly hide: boolean;
  readonly open: boolean;
  readonly onToggle: () => void;
  readonly onChanged: () => void;
};

function Row({ entry: e, device, hide, open, onToggle, onChanged }: RowProps) {
  const o = outcome(e);
  const name = deviceName(e, device, hide);
  const blocked = e.status === 'blocked';
  const detailsId = `query-${String(e.id)}`;

  return (
    <>
      <tr class={open ? 'journal-row journal-row-open' : 'journal-row'} onClick={onToggle}>
        <td class="mono muted col-time">{timeOfDay(e.time)}</td>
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
        <td class="mono muted col-ms">{blocked ? '—' : `${num(e.durationMs)} мс`}</td>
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
  const who = hide ? `«${deviceName}»` : `«${deviceName}» (${e.clientIp})`;
  const [busy, setBusy] = useState(false);
  const blocked = e.status === 'blocked';
  const threat = outcome(e).kind === 'threat';

  const act = async () => {
    setBusy(true);
    await applyRule(e.domain, blocked ? 'allow' : 'block', onChanged);
    setBusy(false);
  };

  return (
    <div class="details">
      <div class="details-why">
        <h3 class="overline">{blocked ? 'Чому заблоковано' : 'Відповідь'}</h3>
        {blocked && e.blockedBy.length > 0 ? (
          e.blockedBy.map((m) => (
            <div key={`${m.list}:${m.rule ?? ''}`} class="why-card">
              <span class="row-icon row-icon-blocked" aria-hidden="true">
                <ListChecks size={16} />
              </span>
              <span>
                Правило <strong class="mono">{m.rule ?? e.domain}</strong>
                <span class="muted"> · список «{groupTitle(m.list)}»</span>
              </span>
            </div>
          ))
        ) : (
          <p class="muted mono">{e.reason}</p>
        )}
        <p class="muted">
          {threat
            ? 'Це домен зі списку загроз: фішинг, шкідливе ПЗ або шахрайство. Дозволяйте його, лише якщо точно знаєте, що сайт безпечний.'
            : blocked
            ? 'Якщо через блокування не працює потрібний сайт чи застосунок — дозвольте домен, і зміна діятиме за секунду.'
            : `Запит від ${who} пройшов. Якщо це реклама чи стеження — заблокуйте домен для всієї мережі.`}
        </p>
      </div>
      <div class="details-actions">
        <h3 class="overline">Що зробити</h3>
        <button
          type="button"
          class={threat ? 'button button-secondary' : blocked ? 'button button-primary' : 'button button-danger'}
          disabled={busy}
          onClick={() => void act()}
        >
          {blocked ? <Check size={16} aria-hidden="true" /> : <Ban size={16} aria-hidden="true" />}
          {blocked ? 'Дозволити для всіх пристроїв' : 'Заблокувати для всіх пристроїв'}
        </button>
      </div>
    </div>
  );
}

function EmptyJournal({ filter }: { readonly filter: QueryFilter }) {
  const filtered = filter.status !== 'all' || filter.client !== null || filter.q.trim() !== '';

  return (
    <div class="empty">
      <strong>{filtered ? 'Нічого не знайдено' : 'Запитів ще немає'}</strong>
      <p>
        {filtered
          ? 'Спробуйте інший фільтр або довший період.'
          : 'Щойно пристрої почнуть ходити в інтернет через spikehog, запити з’являться тут за кілька секунд.'}
      </p>
    </div>
  );
}
