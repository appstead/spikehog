import type { ComponentChildren } from 'preact';
import { Check, ChevronRight, RefreshCw, ShieldAlert, Undo2, X } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { getDevices } from '../../api/devices';
import { checkBrowser, getCheck, getSystem } from '../../api/system';
import { newProbeToken, sendProbe } from '../../lib/browserProbe';
import { t } from '../../i18n';
import { num } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { AddressBox } from '../../ui/AddressBox';
import { Alert } from '../../ui/Alert';
import { DeviceIcon, autoName } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { Segmented } from '../../ui/Segmented';
import { Wizard } from '../../ui/Wizard';
import { deviceSteps, routerName, routers, routerSteps, systemNames, systems } from './guides';
import type { DeviceSystem, Router } from './guides';

/** The check step asks this often while the user reconfigures the router. */
const checkPollMs = 3000;

/** The browser check asks this often, and gives up after this long: the query log is written every 5 s. */
export const probePollMs = 1500;
export const probeGiveUpMs = 15_000;

type Step = 'router' | 'device' | 'check';

export type WelcomeProps = { readonly onDone: () => void };

/** First-run steps 2 and 3: point the router (or one device) at spikehog, then see that it works. */
export function Welcome({ onDone }: WelcomeProps) {
  const [step, setStep] = useState<Step>('router');
  const [system, reload] = useLoad(getSystem);

  if (step === 'check') {
    return (
      <Wizard step={2}>
        <CheckStep onBack={() => { setStep('router'); }} onDone={onDone} />
      </Wizard>
    );
  }

  let address: ComponentChildren;
  switch (system.kind) {
    case 'loading':
      address = <Skeleton height={88} />;
      break;
    case 'error':
      address = <LoadError text={errorText(system.error)} onRetry={reload} />;
      break;
    case 'ok':
      address =
        system.data.dnsAddress === null ? (
          <Alert tone="info">
            {t('welcome.noAddress')}
          </Alert>
        ) : (
          <AddressBox label={t('welcome.primaryDns')} address={system.data.dnsAddress} />
        );
      break;
  }

  const ip = system.kind === 'ok' && system.data.dnsAddress !== null ? system.data.dnsAddress : t('welcome.ipFallback');

  return (
    <Wizard step={1}>
      <div class="card wizard-card wizard-card-wide">
        {step === 'router' ? (
          <RouterStep address={address} ip={ip} />
        ) : (
          <DeviceStep address={address} ip={ip} />
        )}

        <div class="wizard-actions">
          {step === 'router' ? (
            <>
              <button type="button" class="button button-ghost" onClick={onDone}>
                {t('welcome.skip')}
              </button>
              <span class="wizard-actions-end">
                <button type="button" class="button button-secondary" onClick={() => { setStep('device'); }}>
                  {t('welcome.thisDevice')}
                </button>
                <NextButton onClick={() => { setStep('check'); }} />
              </span>
            </>
          ) : (
            <>
              <button type="button" class="button button-ghost" onClick={() => { setStep('router'); }}>
                <Undo2 size={16} aria-hidden="true" />
                {t('welcome.toRouter')}
              </button>
              <NextButton onClick={() => { setStep('check'); }} />
            </>
          )}
        </div>
      </div>
      {system.kind === 'ok' && (
        <p class="page-footnote">
          spikehog {system.data.version}
          {system.data.device !== null && ` · ${system.data.device}`}
          {system.data.dnsAddress !== null && ` · ${system.data.dnsAddress}`}
        </p>
      )}
    </Wizard>
  );
}

function NextButton({ onClick }: { readonly onClick: () => void }) {
  return (
    <button type="button" class="button button-primary" onClick={onClick}>
      {t('welcome.done')}
      <ChevronRight size={16} aria-hidden="true" />
    </button>
  );
}

function Steps({ items }: { readonly items: readonly ComponentChildren[] }) {
  return (
    <ol class="guide-steps">
      {items.map((item, i) => (
        <li key={i}>
          <span class="guide-step-number" aria-hidden="true">
            {i + 1}
          </span>
          <span>{item}</span>
        </li>
      ))}
    </ol>
  );
}

function RouterStep({ address, ip }: { readonly address: ComponentChildren; readonly ip: string }) {
  const [router, setRouter] = useState<Router>('tplink');

  return (
    <>
      <div class="wizard-heading">
        <h1>{t('welcome.routerTitle')}</h1>
        <p>
          {t('welcome.routerText')}
        </p>
      </div>
      {address}
      <div class="guide-picker">
        <span class="guide-picker-label">{t('welcome.yourRouter')}:</span>
        <Segmented
          label={t('welcome.yourRouter')}
          value={router}
          options={routers.map((r) => ({ value: r, label: routerName(r) }))}
          onChange={setRouter}
        />
      </div>
      <Steps items={routerSteps(router, ip)} />
      <div class="warning-note">
        <ShieldAlert size={16} aria-hidden="true" />
        <p>
          {t('welcome.noSecondary')}
        </p>
      </div>
    </>
  );
}

function DeviceStep({ address, ip }: { readonly address: ComponentChildren; readonly ip: string }) {
  const [system, setSystem] = useState<DeviceSystem>('android');

  return (
    <>
      <div class="wizard-heading">
        <h1>{t('welcome.deviceTitle')}</h1>
        <p>
          {t('welcome.deviceText')}
        </p>
      </div>
      {address}
      <div class="guide-picker">
        <span class="guide-picker-label">{t('welcome.yourDevice')}:</span>
        <Segmented
          label={t('welcome.yourDevice')}
          value={system}
          options={systems.map((s) => ({ value: s, label: systemNames[s] }))}
          onChange={setSystem}
        />
      </div>
      <Steps items={deviceSteps(system, ip)} />
    </>
  );
}

type CheckRowProps = {
  readonly state: 'ok' | 'fail' | 'wait';
  readonly title: string;
  readonly detail: string;
};

function CheckRow({ state, title, detail }: CheckRowProps) {
  const Icon = state === 'ok' ? Check : state === 'fail' ? X : RefreshCw;

  return (
    <li class={`check-row check-row-${state}`}>
      <span class="check-icon">
        <Icon
          size={16}
          class={state === 'wait' ? 'spin' : undefined}
          aria-label={state === 'ok' ? t('welcome.ok') : state === 'fail' ? t('welcome.fail') : t('welcome.wait')}
        />
      </span>
      <div>
        <p class="check-title">{title}</p>
        <p class="check-detail">{detail}</p>
      </div>
    </li>
  );
}

/** ok: the browser's lookups reach spikehog; bypass: they do not; unknown: the panel could not tell. */
type ProbeState = 'wait' | 'ok' | 'bypass' | 'unknown';

/** Sends one probe and asks the panel whether it arrived, until it did or probeGiveUpMs passed. */
function useBrowserProbe(): ProbeState {
  const [state, setState] = useState<ProbeState>('wait');

  useEffect(() => {
    const token = newProbeToken();
    const started = Date.now();
    let done = false;
    let failed = false;

    const finish = (s: ProbeState) => {
      done = true;
      clearInterval(timer);
      setState(s);
    };
    const ask = () => {
      checkBrowser(token).then(
        (seen) => {
          if (done) return;
          if (seen) finish('ok');
          else if (Date.now() - started >= probeGiveUpMs) finish(failed ? 'unknown' : 'bypass');
        },
        () => {
          failed = true;
          if (!done && Date.now() - started >= probeGiveUpMs) finish('unknown');
        },
      );
    };

    sendProbe(token);
    const timer = setInterval(ask, probePollMs);

    return () => {
      done = true;
      clearInterval(timer);
    };
  }, []);

  return state;
}

function BrowserRow() {
  const state = useBrowserProbe();
  switch (state) {
    case 'wait':
      return <CheckRow state="wait" title={t('welcome.browserChecking')} detail={t('welcome.browserCheckingText')} />;
    case 'ok':
      return <CheckRow state="ok" title={t('welcome.browserOk')} detail={t('welcome.browserOkText')} />;
    case 'bypass':
      return (
        <CheckRow
          state="fail"
          title={t('welcome.browserBypass')}
          detail={t('welcome.browserBypassText')}
        />
      );
    case 'unknown':
      return <CheckRow state="fail" title={t('welcome.browserUnknown')} detail={t('welcome.browserUnknownText')} />;
  }
}

function CheckStep({ onBack, onDone }: { readonly onBack: () => void; readonly onDone: () => void }) {
  const [check, reloadCheck] = useLoad(getCheck, checkPollMs);
  const [devices] = useLoad(getDevices, checkPollMs);

  let rows: ComponentChildren;
  switch (check.kind) {
    case 'loading':
      rows = <Skeleton height={280} />;
      break;
    case 'error':
      rows = <LoadError text={errorText(check.error)} onRetry={reloadCheck} />;
      break;
    case 'ok': {
      const { dns, lists, thisDevice } = check.data;
      rows = (
        <ul class="check-list">
          <CheckRow
            state={dns.ok ? 'ok' : 'fail'}
            title={dns.ok ? t('welcome.dnsOk') : t('welcome.dnsDown')}
            detail={dns.ok ? t('welcome.dnsMs', { ms: dns.ms }) : t('welcome.dnsDownText')}
          />
          <CheckRow
            state={lists.ok ? 'ok' : 'wait'}
            title={lists.ok ? t('welcome.listsOk') : t('welcome.listsWait')}
            detail={lists.ok ? t('welcome.domains', { count: lists.entries, n: num(lists.entries) }) : t('welcome.listsWaitText')}
          />
          <CheckRow
            state={thisDevice.seen ? 'ok' : 'wait'}
            title={thisDevice.seen ? t('welcome.deviceOk') : t('welcome.deviceWait')}
            detail={
              thisDevice.seen
                ? t('welcome.deviceOkText', { ip: thisDevice.ip })
                : t('welcome.deviceWaitText', { ip: thisDevice.ip })
            }
          />
          {/* before the device uses spikehog at all, its browser cannot either */}
          {thisDevice.seen && <BrowserRow />}
          {devices.kind === 'ok' && (
            <CheckRow
              state="wait"
              title={t('welcome.othersWait')}
              detail={t('welcome.othersText', { online: devices.data.counts.online, all: devices.data.counts.all })}
            />
          )}
        </ul>
      );
      break;
    }
  }

  const online = devices.kind === 'ok' ? devices.data.devices.filter((d) => d.online) : [];

  return (
    <div class="card wizard-card">
      <div class="wizard-heading">
        <h1>{t('welcome.checkTitle')}</h1>
        <p>{t('welcome.checkText')}</p>
      </div>
      {rows}
      {online.length > 0 && (
        <ul class="device-chips" aria-label={t('welcome.connected')}>
          {online.map((d) => (
            <li key={d.id} class="device-chip">
              <DeviceIcon kind={d.kind} size={14} />
              {d.name ?? autoName(d) ?? d.ip}
            </li>
          ))}
        </ul>
      )}
      <Alert tone="info">
        {t('welcome.missing')}
      </Alert>
      <div class="wizard-actions">
        <button type="button" class="button button-ghost" onClick={onBack}>
          <Undo2 size={16} aria-hidden="true" />
          {t('welcome.back')}
        </button>
        <button type="button" class="button button-primary" onClick={onDone}>
          {t('welcome.toOverview')}
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}
