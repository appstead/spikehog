import { Unplug } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getStandby, pairStandby, syncStandbyNow, unpairStandby } from '../../api/standby';
import type { PrimaryInfo, StandbyView } from '../../api/standby';
import { ago, durationWords } from '../../lib/format';
import { plural } from '../../lib/plural';
import { announceStandbyChange } from '../../lib/standby';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { codeText, errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { showToast } from '../../ui/toast';

type StandbyCardProps = {
  /** After a sync or a pairing: the other cards show what was copied. */
  readonly onCopied: () => void;
};

/** Settings → standby: this spikehog copies another one, to answer DNS when that one is off. */
export function StandbyCard({ onCopied }: StandbyCardProps) {
  const [state, reload, replace] = useLoad(getStandby);

  const changed = async () => {
    replace(await getStandby());
    announceStandbyChange();
    onCopied();
  };

  let body: ComponentChildren;
  switch (state.kind) {
    case 'loading':
      body = <Skeleton height={96} />;
      break;
    case 'error':
      body = <LoadError text={errorText(state.error)} onRetry={reload} />;
      break;
    case 'ok':
      body =
        state.data.primary === null ? (
          <PairForm view={state.data} onPaired={changed} />
        ) : (
          <Paired primary={state.data.primary} onChanged={changed} />
        );
      break;
  }

  return (
    <section class="card panel-card" aria-labelledby="standby-title">
      <div class="card-head">
        <div>
          <h2 id="standby-title">Резервний сервер</h2>
          <p>
            Другий spikehog (NAS, старий ноутбук) підстраховує основний: роутер видає його другим DNS-сервером, і мережа
            працює, навіть коли основний вимкнено.
          </p>
        </div>
      </div>
      {body}
    </section>
  );
}

type PairFormProps = { readonly view: StandbyView; readonly onPaired: () => Promise<void> };

function PairForm({ view, onPaired }: PairFormProps) {
  const [address, setAddress] = useState('');
  const [token, setToken] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  const submit = async (e: Event) => {
    e.preventDefault();
    setBusy(true);
    setProblem(null);
    try {
      const fingerprint = await pairStandby(address.trim(), token.trim());
      showToast({ tone: 'success', text: 'Підключено: цей spikehog тепер резервний.' });
      setToken('');
      await onPaired();
      showToast({ tone: 'info', text: `Відбиток сертифіката основного: ${fingerprint.slice(0, 23)}…` });
    } catch (err) {
      setProblem(err instanceof ApiError ? codeText(err.code) : errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      {view.standbys.length > 0 && (
        <p class="setting-text">
          Цей spikehog — основний: його копіюють {view.standbys.length}{' '}
          {plural(view.standbys.length, 'резервний сервер', 'резервні сервери', 'резервних серверів')}. Стан — на Огляді.
        </p>
      )}
      <form class="standby-form" onSubmit={(e) => void submit(e)}>
        <p class="setting-text">
          Щоб зробити резервним цей spikehog: на основному створіть токен з доступом «Резервний сервер» (нижче, у
          «Доступ для AI-асистентів») і вставте його сюди. Цей сервер копіюватиме правила, пристрої й налаштування DNS
          кожні 5 хвилин, а свої замінить ними.
        </p>
        <div class="field">
          <label class="field-label" for="standby-address">
            Адреса основного spikehog
          </label>
          <div class="input">
            <input
              id="standby-address"
              value={address}
              placeholder="192.168.0.42"
              autoComplete="off"
              spellcheck={false}
              required
              onInput={(e) => {
                setAddress(e.currentTarget.value);
              }}
            />
          </div>
          <p class="field-hint">IP-адреса або локальне ім’я; порт HTTPS, якщо не 8443: 192.168.0.42:8443.</p>
        </div>
        <div class="field">
          <label class="field-label" for="standby-token">
            Токен
          </label>
          <div class="input">
            <input
              id="standby-token"
              type="password"
              value={token}
              placeholder="spikehog_…"
              autoComplete="off"
              required
              onInput={(e) => {
                setToken(e.currentTarget.value);
              }}
            />
          </div>
        </div>
        {problem !== null && <Alert tone="error">{problem}</Alert>}
        <div class="update-actions">
          <button type="submit" class="button button-primary" disabled={busy}>
            {busy ? 'Підключаємо…' : 'Зробити резервним'}
          </button>
        </div>
      </form>
    </>
  );
}

type PairedProps = { readonly primary: PrimaryInfo; readonly onChanged: () => Promise<void> };

function Paired({ primary, onChanged }: PairedProps) {
  const [busy, setBusy] = useState(false);
  const [unpairing, setUnpairing] = useState(false);
  const now = Date.now();

  const sync = async () => {
    setBusy(true);
    try {
      await syncStandbyNow();
      showToast({ tone: 'success', text: 'Синхронізовано.' });
    } catch (err) {
      showToast({ tone: 'error', text: err instanceof ApiError ? codeText(err.code) : errorText(err) });
    } finally {
      await onChanged().catch(() => undefined);
      setBusy(false);
    }
  };

  const unpair = async () => {
    setBusy(true);
    try {
      await unpairStandby();
      showToast({ tone: 'success', text: 'Цей spikehog знову самостійний.' });
      await onChanged();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
      setUnpairing(false);
    }
  };

  return (
    <>
      <div class="setting-row">
        <div>
          <p class="setting-title">Копіює з {primary.address}</p>
          <p class="setting-text">
            {primary.lastSync === null ? 'Ще не синхронізувався' : `Синхронізовано ${ago(primary.lastSync, now)}`}
            {primary.release === null ? '' : ` · версія основного ${primary.release}`}
          </p>
        </div>
        <button type="button" class="button button-secondary" disabled={busy} onClick={() => void sync()}>
          Синхронізувати зараз
        </button>
      </div>
      {primary.error !== null && <Alert tone="error">{codeText(primary.error)}</Alert>}
      {primary.clockSkewSec !== 0 && (
        <Alert tone="info">
          Годинники серверів розходяться на {durationWords(Math.abs(primary.clockSkewSec))}. Розклади дитячих пристроїв
          спрацюють на них у різний час — перевірте час на обох.
        </Alert>
      )}
      <p class="setting-text">Відбиток сертифіката основного — має збігатися з показаним на ньому в Налаштуваннях → HTTPS:</p>
      <code class="fingerprint">{primary.fingerprint}</code>
      <div class="update-actions">
        <button
          type="button"
          class="button button-secondary"
          disabled={busy}
          onClick={() => {
            setUnpairing(true);
          }}
        >
          Від’єднати
        </button>
      </div>
      {unpairing && (
        <ConfirmDialog
          icon={<Unplug size={20} />}
          title="Від’єднати від основного?"
          confirmLabel="Від’єднати"
          busy={busy}
          onConfirm={() => void unpair()}
          onCancel={() => {
            setUnpairing(false);
          }}
        >
          Цей spikehog стане самостійним: скопійовані правила й налаштування залишаться, але далі не оновлюватимуться.
        </ConfirmDialog>
      )}
    </>
  );
}
