import { Power } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getDhcp, probeDhcp, setDhcp } from '../../api/dhcp';
import type { DhcpInfo, DhcpProbe, DhcpSettings } from '../../api/dhcp';
import { t, tRich } from '../../i18n';
import type { Key } from '../../i18n';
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
/** spikehog-dhcp takes a saved setting within 2 s: the card asks this often until it serves or says why not. */
const startingPollMs = 2000;

// spikehog-dhcp's reasons for not serving, and for a check that could not run (dhcpconf)
const problems: Readonly<Record<string, Key>> = {
  interface_missing: 'dhcp.interfaceMissing',
  port_busy: 'dhcp.portBusy',
  permission: 'dhcp.permission',
  bad_config: 'dhcp.badConfig',
  socket: 'dhcp.socket',
};

function problemText(code: string): string {
  const key = problems[code];

  return key === undefined ? t('dhcp.failed') : t(key);
}

// what each setting must be, for a field the panel refused
const fieldHints: Readonly<Record<string, Key>> = {
  interface: 'dhcp.hintInterface',
  subnet: 'dhcp.hintSubnet',
  serverIp: 'dhcp.hintServerIp',
  router: 'dhcp.hintRouter',
  rangeStart: 'dhcp.hintRange',
  rangeEnd: 'dhcp.hintRange',
  leaseSeconds: 'dhcp.hintLease',
  reservations: 'dhcp.hintReservations',
};

function fieldText(field: string): string {
  const key = fieldHints[field];

  return key === undefined ? t('dhcp.checkSettings') : t(key, { max: maxLeaseHours });
}

type Mode = { kind: 'view' } | { kind: 'check' } | { kind: 'form'; override: boolean };

/** Turned on, and spikehog-dhcp has neither begun to serve nor said what is in the way. */
function starting(info: DhcpInfo): boolean {
  return info.config?.enabled === true && info.running && info.status?.serving === false && info.status.error === null;
}

/** Settings → DHCP: spikehog hands out addresses instead of the router. Not shown on macOS. */
export function DhcpCard() {
  const [polling, setPolling] = useState(false);
  const [info, reload, replace] = useLoad(getDhcp, polling ? startingPollMs : undefined);
  const waiting = info.kind === 'ok' && starting(info.data);
  useEffect(() => {
    setPolling(waiting);
  }, [waiting]);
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
        <h2 id="dhcp-title">{t('dhcp.title')}</h2>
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
          {t('dhcp.intro')}
        </p>
        <div class="update-actions">
          <button type="button" class="button button-primary button-small" onClick={onSetUp}>
            {t('dhcp.setUp')}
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
      showToast({ tone: 'success', text: t('dhcp.off') });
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
        {tRich('dhcp.notRunning', { command: <code>{commands.restart}</code> })}
      </Alert>
    );
  } else if (starting(info)) {
    state = (
      <p class="setting-text" role="status">
        {t('dhcp.starting')}
      </p>
    );
  } else if (st !== null && !st.serving) {
    state = <Alert tone="error">{problemText(st.error ?? '')}</Alert>;
  } else {
    state = (
      <p class="setting-text" role="status">
        {t('dhcp.serving', { from: cfg.rangeStart, to: cfg.rangeEnd, hours: hours(cfg.leaseSeconds), leases: num(info.leases) })}
      </p>
    );
  }

  return (
    <>
      {st?.conflict != null && (
        <Alert tone="error">
          {t('dhcp.conflict', { server: st.conflict.server })}
        </Alert>
      )}
      {state}
      <div class="update-actions">
        <button type="button" class="button button-secondary button-small" onClick={onEdit}>
          {t('dhcp.change')}
        </button>
        <button
          type="button"
          class="button button-danger button-small"
          onClick={() => {
            setConfirming(true);
          }}
        >
          {t('dhcp.turnOff')}
        </button>
      </div>
      {confirming && (
        <ConfirmDialog
          icon={<Power size={20} />}
          title={t('dhcp.offConfirm')}
          confirmLabel={t('dhcp.turnOff')}
          busy={busy}
          onConfirm={() => void turnOff()}
          onCancel={() => {
            setConfirming(false);
          }}
        >
          {t('dhcp.offText', { server: cfg.serverIp, hours: hours(cfg.leaseSeconds) })}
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
          ? t('dhcp.noAnswer')
          : errorText(err),
      );
    } finally {
      setBusy(false);
    }
  };

  if (iface === '') {
    return (
      <>
        <Alert tone="error">{t('dhcp.noRoute')}</Alert>
        <div class="update-actions">
          <button type="button" class="button button-secondary button-small" onClick={onCancel}>
            {t('dhcp.back')}
          </button>
        </div>
      </>
    );
  }

  return (
    <>
      <p class="setting-text">
        {t('dhcp.routerFirst')}
      </p>
      {probe !== null && probe.servers.length > 0 && (
        <Alert tone="error">
          {t('dhcp.found', { servers: probe.servers.join(', ') })}
        </Alert>
      )}
      {probe !== null && probe.servers.length === 0 && probe.error !== null && (
        <>
          <Alert tone="info">{t('dhcp.checkFailed', { reason: problemText(probe.error) })}</Alert>
          <SettingRow
            title={t('dhcp.routerOff')}
            text={t('dhcp.routerOffText')}
          >
            <Toggle label={t('dhcp.routerOff')} on={override} disabled={busy} onChange={setOverride} />
          </SettingRow>
        </>
      )}
      {failure !== null && <Alert tone="error">{failure}</Alert>}
      <div class="update-actions">
        <button type="button" class="button button-primary button-small" disabled={busy} onClick={() => void check()}>
          {busy ? t('dhcp.checking') : probe === null ? t('dhcp.check') : t('dhcp.recheck')}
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
            {t('dhcp.continue')}
          </button>
        )}
        <button type="button" class="button button-secondary button-small" disabled={busy} onClick={onCancel}>
          {t('dhcp.cancel')}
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

const textFields: readonly { readonly key: TextField; readonly label: Key }[] = [
  { key: 'subnet', label: 'dhcp.subnet' },
  { key: 'router', label: 'dhcp.router' },
  { key: 'serverIp', label: 'dhcp.serverIp' },
  { key: 'rangeStart', label: 'dhcp.rangeStart' },
  { key: 'rangeEnd', label: 'dhcp.rangeEnd' },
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
      showToast({ tone: 'success', text: enabling ? t('dhcp.on') : t('dhcp.saved') });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'bad_dhcp' && typeof err.body.field === 'string') {
        setBad(err.body.field);
      } else if (err instanceof ApiError && ['dhcp_other_server', 'dhcp_probe_needed', 'dhcp_probe_failed'].includes(err.code)) {
        showToast({ tone: 'error', text: t('dhcp.recheckFirst') });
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
        {t('dhcp.formIntro', { iface: values.interface })}
      </p>
      <div class="dhcp-fields">
        {textFields.map(({ key, label }) => (
          <div class="field" key={key}>
            <label class="field-label" for={`dhcp-${key}`}>
              {t(label)}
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
            {t('dhcp.lease')}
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
      {bad !== null && <Alert tone="error">{fieldText(bad)}</Alert>}
      <div class="update-actions">
        <button type="submit" class="button button-primary button-small" disabled={busy}>
          {enabling ? t('dhcp.enable') : t('dhcp.save')}
        </button>
        <button type="button" class="button button-secondary button-small" disabled={busy} onClick={onCancel}>
          {t('dhcp.cancel')}
        </button>
      </div>
    </form>
  );
}
