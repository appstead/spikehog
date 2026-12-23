import { ChevronDown, ChevronRight, Columns2, Columns4, LayoutGrid, List, Lock, Pencil, Search, ShieldCheck, Wifi } from 'lucide-preact';
import { useRef, useState } from 'preact/hooks';

import { getAnomalies } from '../../api/anomalies';
import type { Anomalies } from '../../api/anomalies';
import { deviceKinds, getDevices, maxDeviceName, updateDevice } from '../../api/devices';
import type { Device, DeviceChange, DeviceKind, DeviceList, Profile } from '../../api/devices';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
import { rememberDevicesView, storedDevicesView } from '../../lib/devicesView';
import type { DevicesView } from '../../lib/devicesView';
import { ago, num, percent } from '../../lib/format';
import { navigate } from '../../lib/router';
import { useLoad } from '../../lib/useLoad';
import { phoneQuery, useMedia } from '../../lib/useMedia';
import { Alert } from '../../ui/Alert';
import { AnomalyList } from '../../ui/Anomalies';
import { DeviceIcon, autoName, deviceTitle, kindTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';
import { DeviceCategories } from './DeviceCategories';
import { DeviceIoTRow } from './DeviceIoT';
import { DevicePauseRow, GroupPause } from './DevicePause';
import { DeviceScheduleRow } from './DeviceSchedule';
import { DevicesTransfer } from './DevicesTransfer';
import { approve, QuarantineBar, QuarantineRow } from './Quarantine';

/** Devices come and go; the screen follows them this often. */
const pollMs = 30_000;
/** A device blocking this share of its queries or more gets the number in red. */
const highBlockedShare = 0.3;

type Tab = 'all' | 'online' | 'new';
type Sort = 'queries' | 'name' | 'seen';

const sortLabels: Readonly<Record<Sort, Key>> = {
  queries: 'devices.sortQueries',
  name: 'devices.sortName',
  seen: 'devices.sortSeen',
};

const viewClasses: Readonly<Record<DevicesView, string>> = {
  two: 'device-grid device-grid-two',
  four: 'device-grid',
  list: 'device-list',
};

/** Saves what changed on a device and says what happened; resolves to true on success. */
async function save(d: Device, change: DeviceChange, done: string): Promise<boolean> {
  try {
    const res = await updateDevice(d.id, change);
    showToast({
      tone: 'success',
      text: res.applied ? done : t('devices.pending'),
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
  const [view, setView] = useState(storedDevicesView);
  const phone = useMedia(phoneQuery);
  const [search, setSearch] = useState('');
  const [later, setLater] = useState<ReadonlySet<string>>(new Set());
  // the banner stays on its device while that is new: the list's order changes with every poll
  const asked = useRef<string | null>(null);

  if (state.kind === 'loading') {
    return (
      <>
        <PageHeader title={t('devices.title')} subtitle={t('devices.subtitle')} />
        <Skeleton height={320} />
      </>
    );
  }

  if (state.kind === 'error') {
    return (
      <>
        <PageHeader title={t('devices.title')} subtitle={t('devices.subtitle')} />
        <LoadError text={errorText(state.error)} onRetry={reload} />
      </>
    );
  }

  const { devices, counts, kidsGroups, clock, quarantine, dhcp, you } = state.data;
  const newcomers = devices.filter((d) => d.new && !later.has(d.id));
  const newcomer = newcomers.find((d) => d.id === asked.current) ?? newcomers[0];
  asked.current = newcomer?.id ?? null;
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
        title={t('devices.title')}
        subtitle={t('devices.count', { count: counts.all, n: num(counts.all), online: num(counts.online) })}
      >
        <GroupPause devices={devices} you={you} onSaved={reload} />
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

      {kidsGroups.length === 0 && devices.some((d) => d.profile === 'kids') && <Alert tone="info">{t('devices.noKidsGroups')}</Alert>}

      <QuarantineBar mode={quarantine} onSaved={reload} />

      <div class="filters">
        <Segmented
          label={t('devices.show')}
          value={tab}
          options={[
            { value: 'all', label: t('devices.tabAll'), count: counts.all },
            { value: 'online', label: t('devices.tabOnline'), count: counts.online },
            { value: 'new', label: t('devices.tabNew'), count: counts.new },
          ]}
          onChange={setTab}
        />
        <label class="input search-input">
          <Search size={16} aria-hidden="true" />
          <input
            type="search"
            placeholder={t('devices.searchPlaceholder')}
            aria-label={t('devices.search')}
            value={search}
            onInput={(e) => {
              setSearch(e.currentTarget.value);
            }}
          />
        </label>
        <span class="filters-end">
          <Segmented
            label={t('devices.view')}
            value={phone && view === 'two' ? 'four' : view}
            options={[
              // one tile fills a phone's width, so there is nothing to pick between two and four
              ...(phone
                ? [{ value: 'four' as const, label: t('devices.viewTiles'), icon: <LayoutGrid size={16} aria-hidden="true" /> }]
                : [
                    { value: 'two' as const, label: t('devices.viewTwo'), icon: <Columns2 size={16} aria-hidden="true" /> },
                    { value: 'four' as const, label: t('devices.viewFour'), icon: <Columns4 size={16} aria-hidden="true" /> },
                  ]),
              { value: 'list', label: t('devices.viewList'), icon: <List size={16} aria-hidden="true" /> },
            ]}
            onChange={(v) => {
              setView(v);
              rememberDevicesView(v);
            }}
          />
          <label class="select">
            <span class="sr-only">{t('devices.sort')}</span>
            <select
              value={sort}
              onChange={(e) => {
                const v = e.currentTarget.value;
                setSort(v === 'name' || v === 'seen' ? v : 'queries');
              }}
            >
              {(Object.keys(sortLabels) as Sort[]).map((s) => (
                <option key={s} value={s}>
                  {t(sortLabels[s])}
                </option>
              ))}
            </select>
            <ChevronDown size={16} aria-hidden="true" />
          </label>
        </span>
      </div>

      {devices.length === 0 ? (
        <section class="card empty">
          <strong>{t('devices.none')}</strong>
          <p>{t('devices.noneText')}</p>
        </section>
      ) : shown.length === 0 ? (
        <section class="card empty">
          <strong>{t('devices.nothingFound')}</strong>
          <p>{t('devices.nothingFoundText')}</p>
        </section>
      ) : (
        <ul class={viewClasses[view]}>
          {shown.map((d) => (
            <DeviceCard
              key={d.id}
              device={d}
              clock={clock}
              dhcp={dhcp}
              you={d.id === you}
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
    if (await save(device, { name: name.trim() }, t('devices.savedName', { name: name.trim() }))) {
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
        <strong>{device.quarantined ? t('devices.newQuarantined') : t('devices.newDevice')}</strong>
        <p class="muted">
          {t('devices.connected', {
            what: [autoName(device), device.ip].filter((s) => s !== null).join(' · '),
            ago: ago(device.firstSeen, Date.now()),
          })}
          {device.quarantined ? t('devices.newQuarantinedText') : t('devices.newDeviceText')}
        </p>
      </div>
      <label class="input banner-input">
        <span class="sr-only">{t('devices.deviceName')}</span>
        <input
          placeholder={t('devices.guestPlaceholder')}
          value={name}
          maxLength={maxDeviceName}
          onInput={(e) => {
            setName(e.currentTarget.value);
          }}
        />
      </label>
      <button type="submit" class="button button-primary" disabled={busy || name.trim() === ''}>
        {t('devices.save')}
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
          {t('devices.allow')}
        </button>
      )}
      <button type="button" class="button button-ghost" onClick={onLater}>
        {t('devices.later')}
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
  /** The device this browser runs on. */
  readonly you: boolean;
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

function DeviceCard({ device: d, clock, dhcp, you, onSaved, anomalies, onAnomaliesChanged }: CardProps) {
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const share = d.queriesDay === 0 ? 0 : d.blockedDay / d.queriesDay;

  const setProfile = async (profile: Profile) => {
    setBusy(true);
    const done =
      profile === 'kids' ? t('devices.kidsHint') : profile === 'iot' ? t('devices.iotHint') : t('devices.standardSet', { name: deviceTitle(d) });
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
                aria-label={t('devices.rename', { name: deviceTitle(d), ip: d.ip })}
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
              {d.privateMac && t('devices.privateMac')}
              {d.fixedIp !== null && !d.fixedIpBusy && t('devices.fixedIp')}
              {d.role === 'router' && t('devices.roleRouter')}
              {d.role === 'spikehog' && t('devices.roleSpikehog')}
              {you && t('devices.you')}
            </span>
            {d.fixedIp !== null && d.fixedIpBusy && (
              <span class="device-fixed-busy">{t('devices.fixedIpBusy', { ip: d.fixedIp })}</span>
            )}
          </div>
          <span class={d.online ? 'presence presence-on' : 'presence'}>{d.online ? t('devices.online') : ago(d.lastSeen, Date.now())}</span>
        </div>
      )}
      <div class="device-stats">
        <div class="tile">
          <span>{t('devices.queriesDay')}</span>
          <strong>{num(d.queriesDay)}</strong>
        </div>
        <div class="tile">
          <span>{t('devices.blocked')}</span>
          <strong class={share >= highBlockedShare ? 'text-blocked' : undefined}>{percent(d.blockedDay, d.queriesDay)}</strong>
        </div>
      </div>
      {d.profile === 'kids' ? (
        <DeviceScheduleRow device={d} clock={clock} onSaved={onSaved} />
      ) : (
        <DevicePauseRow device={d} you={you} onSaved={onSaved} />
      )}
      {d.profile === 'kids' && <DeviceCategories device={d} onSaved={onSaved} />}
      {d.profile === 'iot' && <DeviceIoTRow device={d} onSaved={onSaved} />}
      {d.quarantined && <QuarantineRow device={d} onSaved={onSaved} />}
      {anomalies !== null && <AnomalyList data={anomalies} onChanged={onAnomaliesChanged} showDevice={false} />}
      <div class="device-foot">
        <label class={d.profile === 'kids' ? 'select select-small profile-kids' : 'select select-small'}>
          {d.profile === 'kids' ? <Lock size={14} aria-hidden="true" /> : <ShieldCheck size={14} aria-hidden="true" />}
          <span class="sr-only">{t('devices.profileFor', { name: deviceTitle(d), ip: d.ip })}</span>
          <select
            value={d.profile}
            disabled={busy}
            onChange={(e) => {
              const v = e.currentTarget.value;
              void setProfile(v === 'kids' || v === 'iot' ? v : 'standard');
            }}
          >
            <option value="standard">{t('devices.profileStandard')}</option>
            <option value="kids">{t('devices.profileKids')}</option>
            <option value="iot">{t('devices.profileIoT')}</option>
          </select>
          <ChevronDown size={14} aria-hidden="true" />
        </label>
        <button
          type="button"
          class="link-button"
          onClick={() => {
            navigate('journal', { device: d.id });
          }}
        >
          {t('devices.journal')}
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
  // what the form was filled from: the polls go on, and an untouched field must not undo a change made elsewhere
  const [opened] = useState(d);
  const [name, setName] = useState(d.name ?? '');
  const [kind, setKind] = useState<DeviceKind | null>(d.kind);
  const [fixedIp, setFixedIp] = useState(d.fixedIp ?? '');
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    const trimmed = name.trim();
    const ip = fixedIp.trim();
    const change: DeviceChange = {
      ...(trimmed === (opened.name ?? '') ? {} : { name: trimmed }),
      ...(kind === opened.kind ? {} : { kind }),
      ...(ip === (opened.fixedIp ?? '') ? {} : { fixedIp: ip }),
    };
    if (change.name === undefined && change.kind === undefined && change.fixedIp === undefined) {
      onDone(false);

      return;
    }
    setBusy(true);
    const done =
      trimmed !== '' ? t('devices.savedName', { name: trimmed }) : change.name === undefined ? t('devices.saved') : t('devices.nameRemoved');
    const ok = await save(d, change, done);
    setBusy(false);
    if (ok) {
      onDone(true);
    }
  };

  return (
    <form class="device-edit" onSubmit={(e) => void submit(e)}>
      <label class="field">
        <span class="field-label">{t('devices.name')}</span>
        <span class="input">
          <input
            value={name}
            maxLength={maxDeviceName}
            placeholder={autoName(d) ?? t('devices.tvPlaceholder')}
            onInput={(e) => {
              setName(e.currentTarget.value);
            }}
          />
        </span>
      </label>
      <label class="field">
        <span class="field-label">{t('devices.kind')}</span>
        <span class="select">
          <select
            value={kind ?? ''}
            onChange={(e) => {
              const v = e.currentTarget.value;
              setKind(deviceKinds.find((k) => k === v) ?? null);
            }}
          >
            <option value="">{t('devices.noKind')}</option>
            {deviceKinds.map((k) => (
              <option key={k} value={k}>
                {kindTitle(k)}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </span>
      </label>
      {fixedIpEditable && (
        <div class="field">
          <label class="field-label" for={`fixed-ip-${d.id}`}>
            {t('devices.fixedAddress')}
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
          <p class="field-hint">{t('devices.fixedAddressHint')}</p>
        </div>
      )}
      <div class="device-edit-actions">
        <button type="submit" class="button button-primary button-small" disabled={busy}>
          {t('devices.save')}
        </button>
        <button
          type="button"
          class="button button-ghost button-small"
          onClick={() => {
            onDone(false);
          }}
        >
          {t('devices.cancel')}
        </button>
      </div>
    </form>
  );
}
