import type { ComponentChildren } from 'preact';
import { Check, ChevronRight, RefreshCw, ShieldAlert, Undo2, X } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { getDevices } from '../../api/devices';
import { checkBrowser, getCheck, getSystem } from '../../api/system';
import { newProbeToken, sendProbe } from '../../lib/browserProbe';
import { num } from '../../lib/format';
import { plural } from '../../lib/plural';
import { useLoad } from '../../lib/useLoad';
import { AddressBox } from '../../ui/AddressBox';
import { Alert } from '../../ui/Alert';
import { DeviceIcon, autoName } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { Segmented } from '../../ui/Segmented';
import { Wizard } from '../../ui/Wizard';
import { deviceSteps, routerNames, routers, routerSteps, systemNames, systems } from './guides';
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
            Не вдалося визначити адресу spikehog. Це IP-адреса пристрою, на якому він працює, — та сама, що в адресному
            рядку перед «:8080».
          </Alert>
        ) : (
          <AddressBox label="Основний DNS-сервер" address={system.data.dnsAddress} />
        );
      break;
  }

  const ip = system.kind === 'ok' && system.data.dnsAddress !== null ? system.data.dnsAddress : 'адресу spikehog';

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
                Пропустити
              </button>
              <span class="wizard-actions-end">
                <button type="button" class="button button-secondary" onClick={() => { setStep('device'); }}>
                  Налаштую лише цей пристрій
                </button>
                <NextButton onClick={() => { setStep('check'); }} />
              </span>
            </>
          ) : (
            <>
              <button type="button" class="button button-ghost" onClick={() => { setStep('router'); }}>
                <Undo2 size={16} aria-hidden="true" />
                До роутера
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
      Готово, перевірити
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
        <h1>Вкажіть spikehog як DNS у роутері</h1>
        <p>
          Так захист увімкнеться для всіх пристроїв у мережі одразу — телефонів, телевізорів, приставок. Нічого не треба
          встановлювати на них окремо.
        </p>
      </div>
      {address}
      <div class="guide-picker">
        <span class="guide-picker-label">Ваш роутер:</span>
        <Segmented
          label="Ваш роутер"
          value={router}
          options={routers.map((r) => ({ value: r, label: routerNames[r] }))}
          onChange={setRouter}
        />
      </div>
      <Steps items={routerSteps(router, ip)} />
      <div class="warning-note">
        <ShieldAlert size={16} aria-hidden="true" />
        <p>
          Не вказуйте як додатковий DNS інший сервер (наприклад 8.8.8.8) — частина запитів піде повз spikehog, і реклама
          повернеться.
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
        <h1>Вкажіть spikehog як DNS на цьому пристрої</h1>
        <p>
          Підійде, якщо налаштування роутера недоступні. Захищено буде лише цей пристрій — інші налаштуйте так само або
          пізніше через роутер.
        </p>
      </div>
      {address}
      <div class="guide-picker">
        <span class="guide-picker-label">Ваш пристрій:</span>
        <Segmented
          label="Ваш пристрій"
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
          aria-label={state === 'ok' ? 'готово' : state === 'fail' ? 'проблема' : 'чекаємо'}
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
      return <CheckRow state="wait" title="Перевіряємо цей браузер…" detail="чи не має він власного DNS" />;
    case 'ok':
      return <CheckRow state="ok" title="Браузер користується spikehog" detail="власного DNS у нього немає" />;
    case 'bypass':
      return (
        <CheckRow
          state="fail"
          title="Цей браузер обходить spikehog"
          detail="У нього ввімкнено власний DNS: «DNS через HTTPS» у налаштуваннях браузера або приватний ретранслятор iCloud. Вимкніть його, щоб реклама й загрози блокувались і тут."
        />
      );
    case 'unknown':
      return <CheckRow state="fail" title="Не вдалося перевірити браузер" detail="Журнал запитів зараз недоступний." />;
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
            title={dns.ok ? 'spikehog відповідає на DNS-запити' : 'spikehog не відповідає на DNS-запити'}
            detail={dns.ok ? `за ${String(dns.ms)} мс` : 'Перевірте, що контейнер spikehog запущено.'}
          />
          <CheckRow
            state={lists.ok ? 'ok' : 'wait'}
            title={lists.ok ? 'Списки блокування завантажено' : 'Завантажуємо списки блокування…'}
            detail={lists.ok ? `${num(lists.entries)} ${plural(lists.entries, 'домен', 'домени', 'доменів')}` : 'Перший раз це до кількох хвилин.'}
          />
          <CheckRow
            state={thisDevice.seen ? 'ok' : 'wait'}
            title={thisDevice.seen ? 'Цей пристрій захищено' : 'Чекаємо на цей пристрій…'}
            detail={
              thisDevice.seen
                ? `його запити (${thisDevice.ip}) ідуть через spikehog`
                : `від ${thisDevice.ip} ще не було запитів — перепідключіться до Wi-Fi`
            }
          />
          {/* before the device uses spikehog at all, its browser cannot either */}
          {thisDevice.seen && <BrowserRow />}
          {devices.kind === 'ok' && (
            <CheckRow
              state="wait"
              title="Чекаємо на інші пристрої…"
              detail={`${String(devices.data.counts.online)} з ${String(devices.data.counts.all)} уже підключились`}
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
        <h1>Перевіряємо захист</h1>
        <p>Зазвичай це займає до хвилини. Можна не чекати — пристрої з’являтимуться в панелі самі.</p>
      </div>
      {rows}
      {online.length > 0 && (
        <ul class="device-chips" aria-label="Підключені пристрої">
          {online.map((d) => (
            <li key={d.id} class="device-chip">
              <DeviceIcon kind={d.kind} size={14} />
              {d.name ?? autoName(d) ?? d.ip}
            </li>
          ))}
        </ul>
      )}
      <Alert tone="info">
        Пристрій не з’являється? Перепідключіть його до Wi-Fi або перезавантажте — він міг запам’ятати старий DNS.
      </Alert>
      <div class="wizard-actions">
        <button type="button" class="button button-ghost" onClick={onBack}>
          <Undo2 size={16} aria-hidden="true" />
          Назад
        </button>
        <button type="button" class="button button-primary" onClick={onDone}>
          Перейти до огляду
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}
