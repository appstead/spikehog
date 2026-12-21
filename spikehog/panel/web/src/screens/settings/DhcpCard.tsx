import { Power } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getDhcp, probeDhcp, setDhcp } from '../../api/dhcp';
import type { DhcpInfo, DhcpProbe, DhcpSettings } from '../../api/dhcp';
import { num } from '../../lib/format';
import { useCommands } from '../../lib/platform';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

const hourSec = 3600;
const defaultLeaseHours = 12;
const maxLeaseHours = 168;

// spikehog-dhcp's reasons for not serving, and for a check that could not run (dhcpconf)
const problems: Readonly<Record<string, string>> = {
  interface_missing: 'Мережевий інтерфейс зник або змінив адресу. Перевірте налаштування нижче.',
  port_busy: 'Порт DHCP (67) зайнятий іншою програмою на цьому сервері.',
  permission: 'Службі DHCP бракує дозволу слухати порт 67. Перевстановіть spikehog.',
  bad_config: 'Збережені налаштування DHCP пошкоджені. Збережіть їх знову.',
  socket: 'Мережа сервера відмовила службі DHCP. Вона спробує знову.',
};

function problemText(code: string): string {
  return problems[code] ?? 'Служба DHCP не змогла запуститись.';
}

// what each setting must be, for a field the panel refused
const fieldHints: Readonly<Record<string, string>> = {
  interface: 'Немає такого мережевого інтерфейсу.',
  subnet: 'Мережа у вигляді 192.168.0.0/24, від /16 до /30.',
  serverIp: 'Адреса цього сервера в мережі, поза діапазоном.',
  router: 'Адреса роутера в мережі: не цей сервер і не з діапазону.',
  rangeStart: 'Діапазон у межах мережі, від меншої адреси до більшої.',
  rangeEnd: 'Діапазон у межах мережі, від меншої адреси до більшої.',
  leaseSeconds: `Від 1 до ${String(maxLeaseHours)} годин.`,
  reservations: 'Постійна адреса якогось пристрою не з цієї мережі. Приберіть її в картці пристрою.',
};

type Mode = { kind: 'view' } | { kind: 'check' } | { kind: 'form'; override: boolean };

/** Settings → DHCP: spikehog hands out addresses instead of the router. Not shown on macOS. */
export function DhcpCard() {
  const [info, reload, replace] = useLoad(getDhcp);
  const [mode, setMode] = useState<Mode>({ kind: 'view' });

  let body: ComponentChildren;
  switch (info.kind) {
    case 'loading':
      body = <Skeleton height={96} />;
      break;
    case 'error':
      body = <LoadError text={errorText(info.error)} onRetry={reload} />;
      break;
    case 'ok': {
      const data = info.data;
      if (!data.supported) {
        return null;
      }

      const done = (next: DhcpInfo | null) => {
        if (next !== null) {
          replace(next);
        }
        setMode({ kind: 'view' });
      };

      switch (mode.kind) {
        case 'view':
          body = <DhcpState info={data} onSetUp={() => { setMode({ kind: 'check' }); }} onEdit={() => { setMode({ kind: 'form', override: false }); }} onSaved={done} />;
          break;
        case 'check':
          body = <DhcpCheck info={data} onClear={(override) => { setMode({ kind: 'form', override }); }} onCancel={() => { done(null); }} />;
          break;
        case 'form':
          body = (
            <DhcpForm
              info={data}
              override={mode.override}
              onSaved={done}
              onRecheck={() => { setMode({ kind: 'check' }); }}
              onCancel={() => { done(null); }}
            />
          );
          break;
      }
      break;
    }
  }

  return (
    <section class="card panel-card" aria-labelledby="dhcp-title">
      <div class="card-head">
        <h2 id="dhcp-title">DHCP-сервер</h2>
      </div>
      {body}
    </section>
  );
}

function hours(sec: number): string {
  return num(Math.round(sec / hourSec));
}

type StateProps = {
  readonly info: DhcpInfo;
  readonly onSetUp: () => void;
  readonly onEdit: () => void;
  readonly onSaved: (info: DhcpInfo) => void;
};

function DhcpState({ info, onSetUp, onEdit, onSaved }: StateProps) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const commands = useCommands();
  const cfg = info.config;

  if (cfg === null || !cfg.enabled) {
    return (
      <>
        <p class="setting-text">
          Якщо роутер не дає вказати spikehog як DNS-сервер, spikehog може сам роздавати адреси в мережі замість
          роутера. Тоді кожен пристрій отримує його як DNS автоматично, а в списку пристроїв з’являються їхні імена.
        </p>
        <div class="update-actions">
          <button type="button" class="button button-primary button-small" onClick={onSetUp}>
            Налаштувати DHCP
          </button>
        </div>
      </>
    );
  }

  const turnOff = async () => {
    setBusy(true);
    try {
      onSaved(await setDhcp({ ...cfg, enabled: false }));
      setConfirming(false);
      showToast({ tone: 'success', text: 'DHCP-сервер spikehog вимкнено.' });
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  const st = info.status;
  let state: ComponentChildren;
  if (!info.running) {
    state = (
      <Alert tone="error">
        Служба DHCP не відповідає. Пристрої з адресою працюють до кінця оренди; перезапустіть spikehog:{' '}
        <code>{commands.restart}</code>
      </Alert>
    );
  } else if (st !== null && !st.serving) {
    state = <Alert tone="error">{problemText(st.error ?? '')}</Alert>;
  } else {
    state = (
      <p class="setting-text" role="status">
        Роздає адреси {cfg.rangeStart} – {cfg.rangeEnd} на {hours(cfg.leaseSeconds)} год. Пристроїв з адресою зараз:{' '}
        {num(info.leases)}.
      </p>
    );
  }

  return (
    <>
      {st?.conflict != null && (
        <Alert tone="error">
          У мережі відповідає ще один DHCP-сервер ({st.conflict.server}). Два сервери роздають адреси, що конфліктують:
          вимкніть DHCP на роутері.
        </Alert>
      )}
      {state}
      <div class="update-actions">
        <button type="button" class="button button-secondary button-small" onClick={onEdit}>
          Змінити
        </button>
        <button
          type="button"
          class="button button-danger button-small"
          onClick={() => {
            setConfirming(true);
          }}
        >
          Вимкнути
        </button>
      </div>
      {confirming && (
        <ConfirmDialog
          icon={<Power size={20} />}
          title="Вимкнути DHCP-сервер spikehog?"
          confirmLabel="Вимкнути"
          busy={busy}
          onConfirm={() => void turnOff()}
          onCancel={() => {
            setConfirming(false);
          }}
        >
          Спершу ввімкніть DHCP на роутері (розділ LAN або DHCP Server) і вкажіть там адресу {cfg.serverIp} як DNS-сервер,
          якщо роутер це дозволяє. Інакше нові пристрої не отримають адресу, а решта втратить її протягом{' '}
          {hours(cfg.leaseSeconds)} год.
        </ConfirmDialog>
      )}
    </>
  );
}

type CheckProps = {
  readonly info: DhcpInfo;
  readonly onClear: (override: boolean) => void;
  readonly onCancel: () => void;
};

function DhcpCheck({ info, onClear, onCancel }: CheckProps) {
  const iface = info.config?.interface ?? info.proposal?.interface ?? '';
  const [busy, setBusy] = useState(false);
  const [probe, setProbe] = useState<DhcpProbe | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [override, setOverride] = useState(false);

  const check = async () => {
    setBusy(true);
    setProbe(null);
    setFailure(null);
    try {
      const res = await probeDhcp(iface);
      if (res.servers.length === 0 && res.error === null) {
        onClear(false);

        return;
      }
      setProbe(res);
    } catch (err) {
      setFailure(
        err instanceof ApiError && err.code === 'dhcp_not_running'
          ? 'Служба DHCP spikehog не відповіла. Перезапустіть spikehog і спробуйте ще раз.'
          : errorText(err),
      );
    } finally {
      setBusy(false);
    }
  };

  if (iface === '') {
    return (
      <>
        <Alert tone="error">Не вдалося визначити мережу сервера: немає маршруту за замовчуванням.</Alert>
        <div class="update-actions">
          <button type="button" class="button button-secondary button-small" onClick={onCancel}>
            Назад
          </button>
        </div>
      </>
    );
  }

  return (
    <>
      <p class="setting-text">
        Спершу вимкніть DHCP у налаштуваннях роутера (розділ LAN або DHCP Server). Потім перевірте мережу: два DHCP-сервери
        роздають адреси, що конфліктують, і пристрої втрачають інтернет.
      </p>
      {probe !== null && probe.servers.length > 0 && (
        <Alert tone="error">
          У мережі вже працює DHCP-сервер ({probe.servers.join(', ')}) — найпевніше, роутер. Вимкніть на ньому DHCP і
          перевірте ще раз.
        </Alert>
      )}
      {probe !== null && probe.servers.length === 0 && probe.error !== null && (
        <>
          <Alert tone="info">Перевірка не вдалася: {problemText(probe.error)}</Alert>
          <SettingRow
            title="DHCP на роутері вимкнено"
            text="Продовжити без перевірки. Якщо DHCP на роутері ще працює, пристрої втратять інтернет."
          >
            <Toggle label="DHCP на роутері вимкнено" on={override} disabled={busy} onChange={setOverride} />
          </SettingRow>
        </>
      )}
      {failure !== null && <Alert tone="error">{failure}</Alert>}
      <div class="update-actions">
        <button type="button" class="button button-primary button-small" disabled={busy} onClick={() => void check()}>
          {busy ? 'Перевіряю мережу…' : probe === null ? 'Перевірити мережу' : 'Перевірити ще раз'}
        </button>
        {override && (
          <button
            type="button"
            class="button button-secondary button-small"
            disabled={busy}
            onClick={() => {
              onClear(true);
            }}
          >
            Продовжити
          </button>
        )}
        <button type="button" class="button button-secondary button-small" disabled={busy} onClick={onCancel}>
          Скасувати
        </button>
      </div>
    </>
  );
}

type FormProps = {
  readonly info: DhcpInfo;
  readonly override: boolean;
  readonly onSaved: (info: DhcpInfo) => void;
  readonly onRecheck: () => void;
  readonly onCancel: () => void;
};

type TextField = 'serverIp' | 'subnet' | 'router' | 'rangeStart' | 'rangeEnd';

const textFields: readonly { readonly key: TextField; readonly label: string }[] = [
  { key: 'subnet', label: 'Мережа' },
  { key: 'router', label: 'Роутер (шлюз)' },
  { key: 'serverIp', label: 'Адреса spikehog (DNS)' },
  { key: 'rangeStart', label: 'Діапазон: від' },
  { key: 'rangeEnd', label: 'Діапазон: до' },
];

const empty: DhcpSettings = {
  enabled: false,
  interface: '',
  serverIp: '',
  subnet: '',
  router: '',
  rangeStart: '',
  rangeEnd: '',
  leaseSeconds: defaultLeaseHours * hourSec,
};

function DhcpForm({ info, override, onSaved, onRecheck, onCancel }: FormProps) {
  const start = info.config ?? info.proposal ?? empty;
  const enabling = info.config?.enabled !== true;
  const [values, setValues] = useState<DhcpSettings>(start);
  const [leaseHours, setLeaseHours] = useState(String(Math.round(start.leaseSeconds / hourSec)));
  const [bad, setBad] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    const h = Number(leaseHours);
    if (!Number.isInteger(h) || h < 1 || h > maxLeaseHours) {
      setBad('leaseSeconds');

      return;
    }

    setBusy(true);
    try {
      onSaved(await setDhcp({ ...values, enabled: true, leaseSeconds: h * hourSec }, override));
      showToast({ tone: 'success', text: enabling ? 'DHCP-сервер spikehog увімкнено.' : 'Налаштування DHCP збережено.' });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'bad_dhcp' && typeof err.body.field === 'string') {
        setBad(err.body.field);
      } else if (err instanceof ApiError && ['dhcp_other_server', 'dhcp_probe_needed', 'dhcp_probe_failed'].includes(err.code)) {
        showToast({ tone: 'error', text: 'Перевірте мережу ще раз перед увімкненням.' });
        onRecheck();
      } else {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
      <p class="setting-text">
        Значення взято з поточної мережі (інтерфейс {values.interface}). Діапазон не повинен перетинатися з адресами, які
        ви задали пристроям вручну.
      </p>
      <div class="dhcp-fields">
        {textFields.map(({ key, label }) => (
          <div class="field" key={key}>
            <label class="field-label" for={`dhcp-${key}`}>
              {label}
            </label>
            <div class={bad === key ? 'input input-invalid' : 'input'}>
              <input
                id={`dhcp-${key}`}
                value={values[key]}
                maxLength={18}
                inputMode="decimal"
                spellcheck={false}
                aria-invalid={bad === key}
                onInput={(e) => {
                  const v = e.currentTarget.value.trim();
                  setValues((old) => ({ ...old, [key]: v }));
                  setBad(null);
                }}
              />
            </div>
          </div>
        ))}
        <div class="field">
          <label class="field-label" for="dhcp-lease">
            Оренда, годин
          </label>
          <div class={bad === 'leaseSeconds' ? 'input input-invalid' : 'input'}>
            <input
              id="dhcp-lease"
              value={leaseHours}
              inputMode="numeric"
              aria-invalid={bad === 'leaseSeconds'}
              onInput={(e) => {
                setLeaseHours(e.currentTarget.value.trim());
                setBad(null);
              }}
            />
          </div>
        </div>
      </div>
      {bad !== null && <Alert tone="error">{fieldHints[bad] ?? 'Перевірте налаштування.'}</Alert>}
      <div class="update-actions">
        <button type="submit" class="button button-primary button-small" disabled={busy}>
          {enabling ? 'Увімкнути DHCP' : 'Зберегти'}
        </button>
        <button type="button" class="button button-secondary button-small" disabled={busy} onClick={onCancel}>
          Скасувати
        </button>
      </div>
    </form>
  );
}
