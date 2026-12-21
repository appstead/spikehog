import { ChevronDown, ChevronRight, Lock, Pencil, Search, ShieldCheck, Wifi } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { getAnomalies } from '../../api/anomalies';
import type { Anomalies } from '../../api/anomalies';
import { deviceKinds, getDevices, maxDeviceName, updateDevice } from '../../api/devices';
import type { Device, DeviceChange, DeviceKind, DeviceList, Profile } from '../../api/devices';
import { ago, num, percent } from '../../lib/format';
import { plural } from '../../lib/plural';
import { navigate } from '../../lib/router';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { AnomalyList } from '../../ui/Anomalies';
import { DeviceIcon, autoName, deviceTitle, kindTitles } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';
import { DeviceCategories } from './DeviceCategories';
import { DeviceIoTRow } from './DeviceIoT';
import { DeviceScheduleRow } from './DeviceSchedule';
import { DevicesTransfer } from './DevicesTransfer';
import { approve, QuarantineBar, QuarantineRow } from './Quarantine';

/** Devices come and go; the screen follows them this often. */
const pollMs = 30_000;
/** A device blocking this share of its queries or more gets the number in red. */
const highBlockedShare = 0.3;

type Tab = 'all' | 'online' | 'new';
type Sort = 'queries' | 'name' | 'seen';

const sortLabels: Readonly<Record<Sort, string>> = {
  queries: 'За кількістю запитів',
  name: 'За назвою',
  seen: 'За останньою активністю',
};

const kidsHint =
  'Дитячий: блокує вміст 18+ і вмикає безпечний пошук Google, YouTube, Bing і DuckDuckGo. Вимкніть на пристрої «Приватний DNS», інакше він обходить spikehog.';
const iotHint =
  'IoT: тиждень spikehog записує, куди ходить пристрій, і пропонує список. Після вашого перегляду пристрій отримуватиме лише ці домени.';
const noKidsGroups =
  'У вашому config.yml немає групи для дитячих пристроїв — зараз діє лише безпечний пошук. Додайте spikehog-kids у clientGroupsBlock.';

/** Saves what changed on a device and says what happened; resolves to true on success. */
async function save(d: Device, change: DeviceChange, done: string): Promise<boolean> {
  try {
    const res = await updateDevice(d.id, change);
    showToast({
      tone: 'success',
      text: res.applied ? done : 'Збережено. Застосується, щойно spikehog відповість.',
    });

    return true;
  } catch (err) {
    showToast({ tone: 'error', text: errorText(err) });

    return false;
  }
}

export function Devices() {
  const [state, reload] = useLoad(getDevices, pollMs);
  const [anomalies, reloadAnomalies] = useLoad(getAnomalies, pollMs);
  const [tab, setTab] = useState<Tab>('all');
  const [sort, setSort] = useState<Sort>('queries');
  const [search, setSearch] = useState('');
  const [later, setLater] = useState<ReadonlySet<string>>(new Set());

  if (state.kind === 'loading') {
    return (
      <>
        <PageHeader title="Пристрої" subtitle="Пристрої у вашій мережі" />
        <Skeleton height={320} />
      </>
    );
  }

  if (state.kind === 'error') {
    return (
      <>
        <PageHeader title="Пристрої" subtitle="Пристрої у вашій мережі" />
        <LoadError text={errorText(state.error)} onRetry={reload} />
      </>
    );
  }

  const { devices, counts, kidsGroups, clock, quarantine, dhcp } = state.data;
  const newcomer = devices.find((d) => d.new && !later.has(d.id));
  const q = search.trim().toLowerCase();
  const shown = devices
    .filter((d) => (tab === 'online' ? d.online : tab === 'new' ? d.new : true))
    .filter((d) => q === '' || [deviceTitle(d), ...d.addresses, d.mac ?? ''].some((s) => s.toLowerCase().includes(q)))
    .sort((a, b) =>
      sort === 'name'
        ? deviceTitle(a).localeCompare(deviceTitle(b), 'uk')
        : sort === 'seen'
          ? b.lastSeen - a.lastSeen
          : b.queriesDay - a.queriesDay,
    );

  return (
    <>
      <PageHeader
        title="Пристрої"
        subtitle={`${num(counts.all)} ${plural(counts.all, 'пристрій', 'пристрої', 'пристроїв')} у мережі · ${num(counts.online)} зараз онлайн`}
      >
        <DevicesTransfer onImported={reload} />
      </PageHeader>

      {newcomer !== undefined && (
        <NewDeviceBanner
          key={newcomer.id}
          device={newcomer}
          onSaved={reload}
          onLater={() => {
            setLater(new Set([...later, newcomer.id]));
          }}
        />
      )}

      {kidsGroups.length === 0 && devices.some((d) => d.profile === 'kids') && <Alert tone="info">{noKidsGroups}</Alert>}

      <QuarantineBar mode={quarantine} onSaved={reload} />

      <div class="filters">
        <Segmented
          label="Показати"
          value={tab}
          options={[
            { value: 'all', label: 'Усі', count: counts.all },
            { value: 'online', label: 'Онлайн', count: counts.online },
            { value: 'new', label: 'Нові', count: counts.new },
          ]}
          onChange={setTab}
        />
        <label class="input search-input">
          <Search size={16} aria-hidden="true" />
          <input
            type="search"
            placeholder="Назва або IP…"
            aria-label="Пошук пристрою"
            value={search}
            onInput={(e) => {
              setSearch(e.currentTarget.value);
            }}
          />
        </label>
        <span class="filters-end">
          <label class="select">
            <span class="sr-only">Сортувати</span>
            <select
              value={sort}
              onChange={(e) => {
                const v = e.currentTarget.value;
                setSort(v === 'name' || v === 'seen' ? v : 'queries');
              }}
            >
              {(Object.keys(sortLabels) as Sort[]).map((s) => (
                <option key={s} value={s}>
                  {sortLabels[s]}
                </option>
              ))}
            </select>
            <ChevronDown size={16} aria-hidden="true" />
          </label>
        </span>
      </div>

      {devices.length === 0 ? (
        <section class="card empty">
          <strong>Пристроїв ще немає</strong>
          <p>Вони з’являться тут, щойно почнуть ходити в інтернет через spikehog — переконайтесь, що роутер роздає його як DNS.</p>
        </section>
      ) : shown.length === 0 ? (
        <section class="card empty">
          <strong>Нічого не знайдено</strong>
          <p>Спробуйте іншу назву, адресу або вкладку.</p>
        </section>
      ) : (
        <ul class="device-grid">
          {shown.map((d) => (
            <DeviceCard
              key={d.id}
              device={d}
              clock={clock}
              dhcp={dhcp}
              onSaved={reload}
              anomalies={anomalies.kind === 'ok' ? anomaliesOf(anomalies.data, d) : null}
              onAnomaliesChanged={reloadAnomalies}
            />
          ))}
        </ul>
      )}
    </>
  );
}

function NewDeviceBanner({ device, onSaved, onLater }: { readonly device: Device; readonly onSaved: () => void; readonly onLater: () => void }) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    if (name.trim() === '') {
      return;
    }
    setBusy(true);
    if (await save(device, { name: name.trim() }, `Збережено: «${name.trim()}».`)) {
      onSaved();
    }
    setBusy(false);
  };

  return (
    <form class="banner" onSubmit={(e) => void submit(e)}>
      <span class="row-icon row-icon-lg row-icon-brand" aria-hidden="true">
        <Wifi size={18} />
      </span>
      <div class="banner-text">
        <strong>{device.quarantined ? 'Новий пристрій у карантині' : 'У мережі новий пристрій'}</strong>
        <p class="muted">
          {[autoName(device), device.ip].filter((s) => s !== null).join(' · ')} · підключився {ago(device.firstSeen, Date.now())}.
          {device.quarantined
            ? ' Якщо ви знаєте цей пристрій, дозвольте його або дайте назву. Телефон, що змінює MAC-адресу, теж потрапляє сюди знову.'
            : ' Дайте йому назву, щоб журнал був зрозумілим.'}
        </p>
      </div>
      <label class="input banner-input">
        <span class="sr-only">Назва пристрою</span>
        <input
          placeholder="Наприклад, «Ноутбук гостя»"
          value={name}
          maxLength={maxDeviceName}
          onInput={(e) => {
            setName(e.currentTarget.value);
          }}
        />
      </label>
      <button type="submit" class="button button-primary" disabled={busy || name.trim() === ''}>
        Зберегти
      </button>
      {device.quarantined && (
        <button
          type="button"
          class="button button-secondary"
          disabled={busy}
          onClick={() => {
            setBusy(true);
            void approve(device).then((ok) => {
              setBusy(false);
              if (ok) {
                onSaved();
              }
            });
          }}
        >
          Дозволити
        </button>
      )}
      <button type="button" class="button button-ghost" onClick={onLater}>
        Пізніше
      </button>
    </form>
  );
}

function shortMAC(mac: string): string {
  const parts = mac.split(':');

  return parts.length === 6 ? `${parts.slice(0, 3).join(':')}:…:${parts[5] ?? ''}` : mac;
}

type CardProps = {
  readonly device: Device;
  readonly clock: DeviceList['clock'];
  /** spikehog's DHCP server is set up, so the device can get a fixed address. */
  readonly dhcp: boolean;
  readonly onSaved: () => void;
  /** The device's findings; null when it has none or they could not be read. */
  readonly anomalies: Anomalies | null;
  readonly onAnomaliesChanged: () => void;
};

/** A device's findings: by its id, or by its address when the pass knew no device there. */
function anomaliesOf(all: Anomalies, d: Device): Anomalies | null {
  const items = all.items.filter((a) => (a.device === null ? d.addresses.includes(a.ip) : a.device === d.id));

  return items.length === 0 ? null : { items, muted: all.muted };
}

function DeviceCard({ device: d, clock, dhcp, onSaved, anomalies, onAnomaliesChanged }: CardProps) {
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const share = d.queriesDay === 0 ? 0 : d.blockedDay / d.queriesDay;

  const setProfile = async (profile: Profile) => {
    setBusy(true);
    const done = profile === 'kids' ? kidsHint : profile === 'iot' ? iotHint : `«${deviceTitle(d)}»: профіль «Стандартний».`;
    if (await save(d, { profile }, done)) {
      onSaved();
    }
    setBusy(false);
  };

  return (
    <li class={d.new ? 'card device-card device-card-new' : 'card device-card'}>
      {editing ? (
        <EditDevice
          device={d}
          fixedIpEditable={dhcp && d.mac !== null}
          onDone={(saved) => {
            setEditing(false);
            if (saved) {
              onSaved();
            }
          }}
        />
      ) : (
        <div class="device-head">
          <DeviceIcon kind={d.kind} size={20} />
          <div class="device-name">
            <div class="device-title">
              <strong>{deviceTitle(d)}</strong>
              <button
                type="button"
                class="icon-button icon-button-small"
                aria-label={`Перейменувати «${deviceTitle(d)}» (${d.ip})`}
                onClick={() => {
                  setEditing(true);
                }}
              >
                <Pencil size={14} />
              </button>
            </div>
            <span class="mono muted device-address">
              {d.ip}
              {d.mac !== null && ` · ${shortMAC(d.mac)}`}
              {d.privateMac && ' · приватна адреса'}
              {d.fixedIp !== null && ' · постійна адреса'}
            </span>
          </div>
          <span class={d.online ? 'presence presence-on' : 'presence'}>{d.online ? 'онлайн' : ago(d.lastSeen, Date.now())}</span>
        </div>
      )}
      <div class="device-stats">
        <div class="tile">
          <span>Запитів за добу</span>
          <strong>{num(d.queriesDay)}</strong>
        </div>
        <div class="tile">
          <span>Заблоковано</span>
          <strong class={share >= highBlockedShare ? 'text-blocked' : undefined}>{percent(d.blockedDay, d.queriesDay)}</strong>
        </div>
      </div>
      {d.profile === 'kids' && <DeviceScheduleRow device={d} clock={clock} onSaved={onSaved} />}
      {d.profile === 'kids' && <DeviceCategories device={d} onSaved={onSaved} />}
      {d.profile === 'iot' && <DeviceIoTRow device={d} onSaved={onSaved} />}
      {d.quarantined && <QuarantineRow device={d} onSaved={onSaved} />}
      {anomalies !== null && <AnomalyList data={anomalies} onChanged={onAnomaliesChanged} showDevice={false} />}
      <div class="device-foot">
        <label class={d.profile === 'kids' ? 'select select-small profile-kids' : 'select select-small'}>
          {d.profile === 'kids' ? <Lock size={14} aria-hidden="true" /> : <ShieldCheck size={14} aria-hidden="true" />}
          <span class="sr-only">{`Профіль для «${deviceTitle(d)}» (${d.ip})`}</span>
          <select
            value={d.profile}
            disabled={busy}
            onChange={(e) => {
              const v = e.currentTarget.value;
              void setProfile(v === 'kids' || v === 'iot' ? v : 'standard');
            }}
          >
            <option value="standard">Профіль: Стандартний</option>
            <option value="kids">Профіль: Дитячий</option>
            <option value="iot">Профіль: IoT, лише дозволене</option>
          </select>
          <ChevronDown size={14} aria-hidden="true" />
        </label>
        <button
          type="button"
          class="link-button"
          onClick={() => {
            navigate('journal', { client: d.ip });
          }}
        >
          Журнал
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </div>
    </li>
  );
}

type EditProps = {
  readonly device: Device;
  /** The form offers a fixed address: DHCP is set up and the device's MAC address is known. */
  readonly fixedIpEditable: boolean;
  readonly onDone: (saved: boolean) => void;
};

function EditDevice({ device: d, fixedIpEditable, onDone }: EditProps) {
  const [name, setName] = useState(d.name ?? '');
  const [kind, setKind] = useState<DeviceKind | null>(d.kind);
  const [fixedIp, setFixedIp] = useState(d.fixedIp ?? '');
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    const trimmed = name.trim();
    const ip = fixedIp.trim();
    // only what this form changed: the rest may have been changed elsewhere since the list loaded
    const change: DeviceChange = {
      ...(trimmed === (d.name ?? '') ? {} : { name: trimmed }),
      ...(kind === d.kind ? {} : { kind }),
      ...(ip === (d.fixedIp ?? '') ? {} : { fixedIp: ip }),
    };
    if (change.name === undefined && change.kind === undefined && change.fixedIp === undefined) {
      onDone(false);

      return;
    }
    setBusy(true);
    const done = trimmed !== '' ? `Збережено: «${trimmed}».` : change.name === undefined ? 'Збережено.' : 'Назву прибрано.';
    const ok = await save(d, change, done);
    setBusy(false);
    if (ok) {
      onDone(true);
    }
  };

  return (
    <form class="device-edit" onSubmit={(e) => void submit(e)}>
      <label class="field">
        <span class="field-label">Назва</span>
        <span class="input">
          <input
            value={name}
            maxLength={maxDeviceName}
            placeholder={autoName(d) ?? 'Наприклад, «Телевізор у вітальні»'}
            onInput={(e) => {
              setName(e.currentTarget.value);
            }}
          />
        </span>
      </label>
      <label class="field">
        <span class="field-label">Тип</span>
        <span class="select">
          <select
            value={kind ?? ''}
            onChange={(e) => {
              const v = e.currentTarget.value;
              setKind(deviceKinds.find((k) => k === v) ?? null);
            }}
          >
            <option value="">Не вказано</option>
            {deviceKinds.map((k) => (
              <option key={k} value={k}>
                {kindTitles[k]}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </span>
      </label>
      {fixedIpEditable && (
        <div class="field">
          <label class="field-label" for={`fixed-ip-${d.id}`}>
            Постійна адреса
          </label>
          <span class="input">
            <input
              id={`fixed-ip-${d.id}`}
              value={fixedIp}
              maxLength={15}
              inputMode="decimal"
              spellcheck={false}
              placeholder={d.ip}
              onInput={(e) => {
                setFixedIp(e.currentTarget.value);
              }}
            />
          </span>
          <p class="field-hint">DHCP-сервер spikehog завжди видаватиме пристрою цю адресу. Порожньо — будь-яка вільна.</p>
        </div>
      )}
      <div class="device-edit-actions">
        <button type="submit" class="button button-primary button-small" disabled={busy}>
          Зберегти
        </button>
        <button
          type="button"
          class="button button-ghost button-small"
          onClick={() => {
            onDone(false);
          }}
        >
          Скасувати
        </button>
      </div>
    </form>
  );
}
