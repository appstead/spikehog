import { Plus, Tag, Trash2 } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { localSuffixes, maxLocalNames } from '../../api/settings';
import type { LocalName, LocalSuffix, Settings, SettingsChange } from '../../api/settings';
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
          <h2 id="local-names-title">Локальні імена</h2>
          <p>Імена для пристроїв домашньої мережі замість IP-адрес</p>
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
          Додати
        </button>
      </div>
      <SettingRow title="Закінчення імен" text="Спільне для всіх імен. Жодне з них не існує в інтернеті.">
        <Segmented
          label="Закінчення імен"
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
        <p class="setting-text">Ще немає жодного імені.</p>
      ) : (
        <ul class="token-list" aria-label="Локальні імена">
          {names.map((n) => (
            <li key={n.name} class="token-row local-name-row">
              <p class="setting-title token-name">{full(n)}</p>
              <p class="token-used">{n.address}</p>
              <button
                type="button"
                class="button button-danger button-small"
                aria-label={`Видалити ${full(n)}`}
                disabled={busy}
                onClick={() => {
                  setRemoving(n);
                }}
              >
                Видалити
              </button>
            </li>
          ))}
        </ul>
      )}
      <p class="footnote">
        Ім’я запрацює на всіх пристроях за кілька секунд — після перезапуску DNS-сервера. Пристрій має завжди мати цю
        адресу: закріпіть її в роутері (резервування DHCP).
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
          title={`Видалити ${full(removing)}?`}
          confirmLabel="Видалити"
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
          Пристрої перестануть знаходити його за цим ім’ям.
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
      setProblem('Ім’я — латинські літери, цифри й дефіс (не на початку й не в кінці), без крапок.');

      return;
    }
    if (names.some((n) => n.name === label)) {
      setProblem(`${label}.${suffix} уже є.`);

      return;
    }
    if (address.trim() === '') {
      setProblem('Вкажіть IP-адресу пристрою.');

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
      title="Нове ім’я"
      text="Адреса — з домашньої мережі: 192.168.x.x, 10.x.x.x, 172.16–31.x.x або IPv6 fd…"
      busy={busy}
      onClose={onClose}
    >
      <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="field">
          <label class="field-label" for="local-name">
            Ім’я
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
            IP-адреса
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
            Скасувати
          </button>
          <button type="submit" class="button button-primary" disabled={busy}>
            Додати
          </button>
        </div>
      </form>
    </Dialog>
  );
}
