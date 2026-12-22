import { Ban, Check, ChevronDown, Search } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { allowForIoT, getDevices, updateDevice } from '../../api/devices';
import type { Device } from '../../api/devices';
import { removeRule } from '../../api/rules';
import { checkSite } from '../../api/sitecheck';
import type { SiteCheck } from '../../api/sitecheck';
import { t } from '../../i18n';
import { clockTime } from '../../lib/format';
import { groupTitle, threatsGroup } from '../../lib/groups';
import { queryParam } from '../../lib/router';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { deviceTitle } from '../../ui/DeviceIcon';
import { applyRule, changeText, ruleErrorText } from '../../ui/ruleActions';
import { showToast } from '../../ui/toast';

/** The more time a kids device gets from the answer to a schedule block, as Telegram's button gives. */
const moreMinutes = 30;

/** "Why does this site not work?": a domain and, optionally, a device; the answer names the cause and a fix. */
export function SiteCheckCard() {
  const [devices] = useLoad(getDevices);
  const [domain, setDomain] = useState(() => queryParam('check') ?? '');
  const [device, setDevice] = useState('');
  const [result, setResult] = useState<SiteCheck | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  const run = async (name: string, id: string) => {
    if (name.trim() === '') {
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      setResult(await checkSite(name.trim(), id === '' ? null : id));
    } catch (err) {
      setResult(null);
      setProblem(ruleErrorText(err));
    } finally {
      setBusy(false);
    }
  };

  // opened from the journal: the row's domain, for the device behind its address
  const list = devices.kind === 'ok' ? devices.data.devices : null;
  useEffect(() => {
    const name = queryParam('check');
    if (list === null || name === null) {
      return;
    }
    const ip = queryParam('ip');
    const id = list.find((d) => ip !== null && d.addresses.includes(ip))?.id ?? '';
    setDevice(id);
    void run(name, id);
  }, [list]);

  return (
    <section class="card panel-card site-check" aria-labelledby="site-check-title">
      <div class="card-head">
        <div>
          <h2 id="site-check-title">{t('sitecheck.title')}</h2>
          <p>{t('sitecheck.text')}</p>
        </div>
      </div>
      <form
        class="rule-form"
        onSubmit={(e) => {
          e.preventDefault();
          void run(domain, device);
        }}
      >
        <label class={problem === null ? 'input' : 'input input-invalid'}>
          <span class="sr-only">{t('sitecheck.domain')}</span>
          <input
            class="mono"
            placeholder="example.com"
            value={domain}
            maxLength={253}
            autoCapitalize="off"
            spellcheck={false}
            aria-invalid={problem !== null}
            onInput={(e) => {
              setDomain(e.currentTarget.value);
            }}
          />
        </label>
        <label class="select">
          <span class="sr-only">{t('sitecheck.device')}</span>
          <select
            value={device}
            onChange={(e) => {
              setDevice(e.currentTarget.value);
            }}
          >
            <option value="">{t('sitecheck.anyDevice')}</option>
            {(list ?? []).map((d) => (
              <option key={d.id} value={d.id}>
                {deviceTitle(d)}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <button type="submit" class="button button-primary" disabled={busy || domain.trim() === ''}>
          <Search size={16} aria-hidden="true" />
          {t('sitecheck.check')}
        </button>
      </form>
      {problem !== null && <Alert tone="error">{problem}</Alert>}
      {result !== null && (
        <SiteAnswer
          check={result}
          device={list?.find((d) => d.id === result.device?.id) ?? null}
          onChanged={() => void run(result.domain, result.device?.id ?? '')}
        />
      )}
    </section>
  );
}

type AnswerProps = {
  readonly check: SiteCheck;
  readonly device: Device | null;
  readonly onChanged: () => void;
};

function SiteAnswer({ check, device, onChanged }: AnswerProps) {
  const who = check.device === null ? t('sitecheck.forAny') : t('sitecheck.forDevice', { device: deviceName(check, device) });
  const threat = check.blockedBy.some((m) => m.list === threatsGroup);

  return (
    <div class="site-answer" role="status">
      <div class="site-answer-head">
        <Badge tone={check.blocked ? 'blocked' : 'allowed'}>
          {check.blocked ? <Ban size={12} aria-hidden="true" /> : <Check size={12} aria-hidden="true" />}
          {check.blocked ? t('sitecheck.blocked') : t('sitecheck.notBlocked')}
        </Badge>
        <span class="muted">{who}</span>
      </div>
      <p>{causeText(check, device)}</p>
      {threat && <Alert tone="info">{t('journal.threatHint')}</Alert>}
      <SiteAction check={check} device={device} onChanged={onChanged} />
    </div>
  );
}

function deviceName(check: SiteCheck, device: Device | null): string {
  if (device !== null) {
    return deviceTitle(device);
  }

  return check.device === null || check.device.name === '' ? (check.device?.ip ?? '') : check.device.name;
}

function causeText(check: SiteCheck, device: Device | null): string {
  const domain = check.domain;
  const name = deviceName(check, device);

  switch (check.cause) {
    case 'paused':
      return t('sitecheck.paused');
    case 'pause':
      return check.until === null
        ? t('sitecheck.pause', { device: name })
        : t('sitecheck.pauseUntil', { device: name, time: clockTime(check.until, Date.now()) });
    case 'iot':
      return t('sitecheck.iot', { domain, device: name });
    case 'quarantine':
      return t('sitecheck.quarantine', { device: name });
    case 'schedule':
      return check.until === null
        ? t('sitecheck.schedule', { device: name })
        : t('sitecheck.scheduleUntil', { device: name, time: clockTime(check.until, Date.now()) });
    case 'rule':
      return t('sitecheck.rule', { domain, rule: blockingRule(check)?.domain ?? domain });
    case 'list':
      return t('sitecheck.list', { domain, lists: check.blockedBy.map((m) => groupTitle(m.list)).join(', ') });
    case 'allowRule':
      return t('sitecheck.allowRule', { domain });
    case 'none':
      return t('sitecheck.none', { domain });
    default: {
      const never: never = check.cause;

      return never;
    }
  }
}

/** The user's block rule behind a CauseRule answer: the one Blocky named, else one that covers the domain. */
function blockingRule(check: SiteCheck) {
  const named = check.blockedBy.find((m) => m.list === 'mine')?.rule;
  const blocks = check.rules.filter((r) => r.action === 'block');

  return blocks.find((r) => r.domain === named) ?? blocks[0];
}

function SiteAction({ check, device, onChanged }: AnswerProps) {
  const [busy, setBusy] = useState(false);

  const act = async (work: () => Promise<void>) => {
    setBusy(true);
    try {
      await work();
      onChanged();
    } catch (err) {
      showToast({ tone: 'error', text: ruleErrorText(err) });
    } finally {
      setBusy(false);
    }
  };

  const button = (label: string, work: () => Promise<void>) => (
    <div class="setting-buttons">
      <button type="button" class="button button-primary" disabled={busy} onClick={() => void act(work)}>
        <Check size={16} aria-hidden="true" />
        {label}
      </button>
    </div>
  );

  const id = check.device?.id ?? '';
  const name = deviceName(check, device);

  switch (check.cause) {
    case 'list':
      return button(t('journal.allowAll'), async () => {
        await applyRule(check.domain, 'allow');
      });
    case 'rule': {
      const rule = blockingRule(check);
      if (rule === undefined) {
        return null;
      }
      if (rule.source === 'file') {
        return <p class="muted">{t('lists.fromFile', { file: 'denylist' })}</p>;
      }

      return button(t('sitecheck.removeRule'), async () => {
        const change = await removeRule(rule.domain, 'block');
        showToast({ tone: 'success', text: changeText(change, 'allow') });
      });
    }
    case 'iot':
      return button(t('sitecheck.addToList'), async () => {
        const applied = await allowForIoT(check.device?.ip ?? '', check.domain);
        showToast({
          tone: 'success',
          text: applied ? t('journal.addedToList', { domain: check.domain, who: name }) : t('journal.savedPending'),
        });
      });
    case 'pause':
      return button(t('devicePause.resume'), async () => {
        await updateDevice(id, { override: { mode: null } });
        showToast({ tone: 'success', text: t('devicePause.resumed', { name }) });
      });
    case 'quarantine':
      return button(t('sitecheck.approve'), async () => {
        await updateDevice(id, { approve: true });
        showToast({ tone: 'success', text: t('sitecheck.approved', { device: name }) });
      });
    case 'schedule':
      return button(t('sitecheck.moreTime', { minutes: moreMinutes }), async () => {
        await updateDevice(id, { override: { mode: 'kids', minutes: moreMinutes } });
        showToast({ tone: 'success', text: t('sitecheck.moreTimeDone', { minutes: moreMinutes }) });
      });
    case 'paused':
    case 'allowRule':
    case 'none':
      return null;
    default: {
      const never: never = check.cause;

      return never;
    }
  }
}
