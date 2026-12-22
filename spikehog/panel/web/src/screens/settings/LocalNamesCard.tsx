import { Plus, Tag, Trash2 } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { localSuffixes, maxLocalNames } from '../../api/settings';
import type { LocalName, LocalSuffix, Settings, SettingsChange } from '../../api/settings';
import { t } from '../../i18n';
import { Alert } from '../../ui/Alert';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { Dialog } from '../../ui/Dialog';
import { Segmented } from '../../ui/Segmented';
import { SettingRow } from '../../ui/SettingRow';

/** The DNS label rule the server applies (RFC 1123), checked here first for a quick answer. */
const labelPattern = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

type Props = {
  readonly settings: Settings;
  readonly busy: boolean;
  readonly save: (change: SettingsChange) => Promise<boolean>;
};

/** Settings → local names: nas.lan instead of 192.168.0.10, on every device that uses spikehog. */
export function LocalNamesCard({ settings, busy, save }: Props) {
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<LocalName | null>(null);
  const names = settings.localNames;
  // with no names the server keeps no suffix: the one chosen goes with the first name
  const [draftSuffix, setDraftSuffix] = useState(settings.localSuffix);
  useEffect(() => {
    if (names.length > 0) {
      setDraftSuffix(settings.localSuffix);
    }
  }, [names.length, settings.localSuffix]);
  const suffix = names.length > 0 ? settings.localSuffix : draftSuffix;
  const full = (n: LocalName) => `${n.name}.${suffix}`;

  return (
    <section class="card panel-card" aria-labelledby="local-names-title">
      <div class="card-head">
        <div>
          <h2 id="local-names-title">{t('names.title')}</h2>
          <p>{t('names.text')}</p>
        </div>
        <button
          type="button"
          class="button button-primary"
          disabled={busy || names.length >= maxLocalNames}
          onClick={() => {
            setAdding(true);
          }}
        >
          <Plus size={16} aria-hidden="true" />
          {t('names.add')}
        </button>
      </div>
      <SettingRow title={t('names.suffix')} text={t('names.suffixText')}>
        <Segmented
          label={t('names.suffix')}
          value={suffix}
          options={localSuffixes.map((s) => ({ value: s, label: `.${s}` }))}
          onChange={(s) => {
            if (names.length === 0) {
              setDraftSuffix(s);
            } else if (!busy && s !== suffix) {
              void save({ localSuffix: s });
            }
          }}
        />
      </SettingRow>
      {names.length === 0 ? (
        <p class="setting-text">{t('names.none')}</p>
      ) : (
        <ul class="token-list" aria-label={t('names.title')}>
          {names.map((n) => (
            <li key={n.name} class="token-row local-name-row">
              <p class="setting-title token-name">{full(n)}</p>
              <p class="token-used">{n.address}</p>
              <button
                type="button"
                class="button button-danger button-small"
                aria-label={t('names.removeName', { name: full(n) })}
                disabled={busy}
                onClick={() => {
                  setRemoving(n);
                }}
              >
                {t('names.remove')}
              </button>
            </li>
          ))}
        </ul>
      )}
      <p class="footnote">
        {t('names.footnote')}
      </p>
      {adding && (
        <AddNameDialog
          suffix={suffix}
          names={names}
          save={save}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
      {removing !== null && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title={t('names.removeConfirm', { name: full(removing) })}
          confirmLabel={t('names.remove')}
          busy={busy}
          onConfirm={() => {
            void save({ localNames: names.filter((n) => n.name !== removing.name) }).then(() => {
              setRemoving(null);
            });
          }}
          onCancel={() => {
            setRemoving(null);
          }}
        >
          {t('names.removeText')}
        </ConfirmDialog>
      )}
    </section>
  );
}

function AddNameDialog({
  suffix,
  names,
  save,
  onClose,
}: {
  readonly suffix: LocalSuffix;
  readonly names: readonly LocalName[];
  readonly save: (change: SettingsChange) => Promise<boolean>;
  readonly onClose: () => void;
}) {
  const [name, setName] = useState('');
  const [address, setAddress] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    const label = name.trim().toLowerCase();
    if (!labelPattern.test(label)) {
      setProblem(t('names.bad'));

      return;
    }
    if (names.some((n) => n.name === label)) {
      setProblem(t('names.taken', { name: `${label}.${suffix}` }));

      return;
    }
    if (address.trim() === '') {
      setProblem(t('names.noAddress'));

      return;
    }

    setBusy(true);
    // a refused name shows the settings screen's toast; the dialog stays open to fix it
    const saved = await save({ localSuffix: suffix, localNames: [...names, { name: label, address: address.trim() }] });
    setBusy(false);
    if (saved) {
      onClose();
    }
  };

  return (
    <Dialog
      icon={<Tag size={20} />}
      tone="brand"
      title={t('names.new')}
      text={t('names.newText')}
      busy={busy}
      onClose={onClose}
    >
      <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="field">
          <label class="field-label" for="local-name">
            {t('names.name')}
          </label>
          <div class={problem === null ? 'input' : 'input input-invalid'}>
            <input
              id="local-name"
              value={name}
              maxLength={63}
              placeholder="nas"
              autoFocus
              autoCapitalize="off"
              spellcheck={false}
              onInput={(e) => {
                setName(e.currentTarget.value);
                setProblem(null);
              }}
            />
            <span class="input-suffix">.{suffix}</span>
          </div>
        </div>
        <div class="field">
          <label class="field-label" for="local-address">
            {t('names.address')}
          </label>
          <div class={problem === null ? 'input' : 'input input-invalid'}>
            <input
              id="local-address"
              value={address}
              maxLength={45}
              placeholder="192.168.0.10"
              inputMode="decimal"
              spellcheck={false}
              onInput={(e) => {
                setAddress(e.currentTarget.value);
                setProblem(null);
              }}
            />
          </div>
        </div>
        {problem !== null && <Alert tone="error">{problem}</Alert>}
        <div class="dialog-actions">
          <button type="button" class="button button-secondary" disabled={busy} onClick={onClose}>
            {t('names.cancel')}
          </button>
          <button type="submit" class="button button-primary" disabled={busy}>
            {t('names.add')}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
