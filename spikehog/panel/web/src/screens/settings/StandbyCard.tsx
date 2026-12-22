import { Unplug } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getPrimaryFingerprint, getStandby, pairStandby, syncStandbyNow, unpairStandby } from '../../api/standby';
import type { PrimaryInfo, StandbyView } from '../../api/standby';
import { t } from '../../i18n';
import { ago, durationWords } from '../../lib/format';
import { announceStandbyChange } from '../../lib/standby';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { codeText, errorText } from '../../ui/errors';
import { Fingerprint } from '../../ui/HttpsNote';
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
          <h2 id="standby-title">{t('standbyCard.title')}</h2>
          <p>
            {t('standbyCard.text')}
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
  // the certificate found at the address; the token goes to it only once the user has compared it
  const [found, setFound] = useState<string | null>(null);

  const run = async (step: () => Promise<void>) => {
    setBusy(true);
    setProblem(null);
    try {
      await step();
    } catch (err) {
      setProblem(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const find = (e: Event) => {
    e.preventDefault();
    void run(async () => {
      setFound(await getPrimaryFingerprint(address.trim()));
    });
  };

  const pair = (fingerprint: string) => {
    void run(async () => {
      try {
        await pairStandby({ address: address.trim(), token: token.trim(), fingerprint });
      } catch (err) {
        setFound(null);
        if (err instanceof ApiError && err.code === 'primary_changed') {
          setProblem(t('standbyCard.otherAnswer'));

          return;
        }
        throw err;
      }
      showToast({ tone: 'success', text: t('standbyCard.paired') });
      await onPaired();
    });
  };

  if (found !== null) {
    return (
      <div class="standby-form">
        <p class="setting-title">{t('standbyCard.compare', { address: address.trim() })}</p>
        <Fingerprint value={found} />
        <p class="setting-text">{t('standbyCard.compareText')}</p>
        <div class="update-actions">
          <button
            type="button"
            class="button button-primary"
            disabled={busy}
            onClick={() => {
              pair(found);
            }}
          >
            {busy ? t('standbyCard.pairing') : t('standbyCard.same')}
          </button>
          <button
            type="button"
            class="button button-secondary"
            disabled={busy}
            onClick={() => {
              setFound(null);
            }}
          >
            {t('common.cancel')}
          </button>
        </div>
      </div>
    );
  }

  return (
    <>
      {view.standbys.length > 0 && (
        <p class="setting-text">
          {t('standbyCard.primary', { count: view.standbys.length })}
        </p>
      )}
      <form class="standby-form" onSubmit={find}>
        <p class="setting-text">
          {t('standbyCard.how')}
        </p>
        <div class="field">
          <label class="field-label" for="standby-address">
            {t('standbyCard.address')}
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
          <p class="field-hint">{t('standbyCard.addressHint')}</p>
        </div>
        <div class="field">
          <label class="field-label" for="standby-token">
            {t('standbyCard.token')}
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
            {busy ? t('standbyCard.checking') : t('standbyCard.pair')}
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
      showToast({ tone: 'success', text: t('standbyCard.synced') });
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
      showToast({ tone: 'success', text: t('standbyCard.alone') });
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
          <p class="setting-title">{t('standbyCard.copies', { address: primary.address })}</p>
          <p class="setting-text">
            {primary.lastSync === null ? t('standbyCard.never') : t('standbyCard.syncedAgo', { ago: ago(primary.lastSync, now) })}
            {primary.release === null ? '' : t('standbyCard.release', { release: primary.release })}
          </p>
        </div>
        <button type="button" class="button button-secondary" disabled={busy} onClick={() => void sync()}>
          {t('standbyCard.syncNow')}
        </button>
      </div>
      {primary.error !== null && <Alert tone="error">{codeText(primary.error)}</Alert>}
      {primary.clockSkewSec !== 0 && (
        <Alert tone="info">
          {t('standbyCard.skew', { duration: durationWords(Math.abs(primary.clockSkewSec)) })}
        </Alert>
      )}
      <p class="setting-text">{t('standbyCard.fingerprintHint')}</p>
      <Fingerprint value={primary.fingerprint} />
      <div class="update-actions">
        <button
          type="button"
          class="button button-secondary"
          disabled={busy}
          onClick={() => {
            setUnpairing(true);
          }}
        >
          {t('standbyCard.unpair')}
        </button>
      </div>
      {unpairing && (
        <ConfirmDialog
          icon={<Unplug size={20} />}
          title={t('standbyCard.unpairConfirm')}
          confirmLabel={t('standbyCard.unpair')}
          busy={busy}
          onConfirm={() => void unpair()}
          onCancel={() => {
            setUnpairing(false);
          }}
        >
          {t('standbyCard.unpairText')}
        </ConfirmDialog>
      )}
    </>
  );
}
