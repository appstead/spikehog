import type { ComponentChildren } from 'preact';
import { Fingerprint, Plus, Trash2 } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { addPasskey, getPasskeys, maxPasskeyName, maxPasskeys, removePasskey } from '../../api/passkeys';
import type { Passkey } from '../../api/passkeys';
import { ago, shortDate } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { isCancelled, passkeyBlock } from '../../lib/webauthn';
import type { PasskeyBlock } from '../../lib/webauthn';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { Dialog } from '../../ui/Dialog';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { passkeyBlockText, passkeyErrorText } from '../../ui/passkeyText';
import { PasswordField } from '../../ui/PasswordField';
import { showToast } from '../../ui/toast';

/** Settings → passkeys: log in with Face ID, Touch ID, Windows Hello or a security key instead of the password. */
export function PasskeysCard() {
  const [state, reload] = useLoad(getPasskeys);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Passkey | null>(null);
  const [busy, setBusy] = useState(false);

  const remove = async (pk: Passkey) => {
    setBusy(true);
    try {
      await removePasskey(pk.id);
      showToast({ tone: 'success', text: `Passkey «${pk.name}» видалено` });
    } catch (err) {
      if (!(err instanceof ApiError && err.code === 'passkey_not_found')) {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
      setRemoving(null);
      reload();
    }
  };

  let block: PasskeyBlock | null = null;
  let body: ComponentChildren;
  switch (state.kind) {
    case 'loading':
      body = <Skeleton height={120} />;
      break;
    case 'error':
      body = <LoadError text={errorText(state.error)} onRetry={reload} />;
      break;
    case 'ok': {
      block = passkeyBlock() ?? (state.data.here.available ? null : (state.data.here.reason ?? 'insecure'));
      body = (
        <>
          {block !== null && <Alert tone="info">{passkeyBlockText(block)}</Alert>}
          {state.data.items.length === 0 ? (
            <p class="setting-text">Ще немає жодного passkey: вхід лише паролем.</p>
          ) : (
            <PasskeyList
              items={state.data.items}
              onRemove={(pk) => {
                setRemoving(pk);
              }}
            />
          )}
        </>
      );
      break;
    }
  }

  const full = state.kind === 'ok' && state.data.items.length >= maxPasskeys;

  return (
    <section class="card panel-card" aria-labelledby="passkeys-title">
      <div class="card-head">
        <div>
          <h2 id="passkeys-title">Passkey</h2>
          <p>Вхід без пароля: Face ID, Touch ID, Windows Hello або ключ безпеки</p>
        </div>
        <button
          type="button"
          class="button button-primary"
          disabled={state.kind !== 'ok' || block !== null || full}
          onClick={() => {
            setAdding(true);
          }}
        >
          <Plus size={16} aria-hidden="true" />
          Додати
        </button>
      </div>
      {body}
      <p class="footnote">
        Passkey працює лише на тій адресі, де його створено. Пароль лишається запасним входом; скидання пароля на
        сервері видаляє всі passkey.
      </p>
      {adding && (
        <AddPasskeyDialog
          onAdded={(pk) => {
            setAdding(false);
            showToast({ tone: 'success', text: `Passkey «${pk.name}» додано` });
            reload();
          }}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
      {removing !== null && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title={`Видалити «${removing.name}»?`}
          confirmLabel="Видалити"
          busy={busy}
          onConfirm={() => void remove(removing)}
          onCancel={() => {
            setRemoving(null);
          }}
        >
          З цим passkey більше не вийде увійти. Сам ключ на пристрої видаліть у його налаштуваннях паролів.
        </ConfirmDialog>
      )}
    </section>
  );
}

function PasskeyList({ items, onRemove }: { readonly items: readonly Passkey[]; readonly onRemove: (pk: Passkey) => void }) {
  const now = Date.now();

  return (
    <ul class="token-list" aria-label="Passkey">
      {items.map((pk) => (
        <li key={pk.id} class="token-row">
          <div class="token-name">
            <p class="setting-title">{pk.name}</p>
            <p class="setting-text">Створено {shortDate(pk.createdAt)}</p>
          </div>
          <Badge tone="brand">{pk.host}</Badge>
          <p class="token-used">{pk.lastUsedAt === null ? 'Ще не використовувався' : `Вхід ${ago(pk.lastUsedAt, now)}`}</p>
          <button
            type="button"
            class="button button-danger button-small"
            aria-label={`Видалити «${pk.name}»`}
            onClick={() => {
              onRemove(pk);
            }}
          >
            Видалити
          </button>
        </li>
      ))}
    </ul>
  );
}

function AddPasskeyDialog({ onAdded, onClose }: { readonly onAdded: (pk: Passkey) => void; readonly onClose: () => void }) {
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    if (name.trim() === '') {
      setProblem('Дайте passkey назву, щоб потім знати, який видаляти.');

      return;
    }
    if (password === '') {
      setProblem('Введіть пароль до панелі.');

      return;
    }

    setBusy(true);
    try {
      onAdded(await addPasskey(password, name.trim()));
    } catch (err) {
      setPassword('');
      setProblem(isCancelled(err) ? 'Створення passkey скасовано.' : passkeyErrorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      icon={<Fingerprint size={20} />}
      tone="brand"
      title="Новий passkey"
      text="Пароль потрібен ще раз: так ніхто не додасть свій passkey з чужої відкритої сесії."
      busy={busy}
      onClose={onClose}
    >
      <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="field">
          <label class="field-label" for="passkey-name">
            Назва
          </label>
          <div class={problem === null ? 'input' : 'input input-invalid'}>
            <input
              id="passkey-name"
              value={name}
              maxLength={maxPasskeyName}
              placeholder="iPhone · Face ID"
              autoFocus
              onInput={(e) => {
                setName(e.currentTarget.value);
                setProblem(null);
              }}
            />
          </div>
        </div>
        <PasswordField
          id="passkey-password"
          label="Пароль до панелі"
          value={password}
          onInput={(v) => {
            setPassword(v);
            setProblem(null);
          }}
          autoComplete="current-password"
          invalid={problem !== null}
          {...(problem === null ? {} : { describedBy: 'passkey-problem' })}
        />
        {problem !== null && (
          <Alert tone="error" id="passkey-problem">
            {problem}
          </Alert>
        )}
        <div class="dialog-actions">
          <button type="button" class="button button-secondary" disabled={busy} onClick={onClose}>
            Скасувати
          </button>
          <button type="submit" class="button button-primary" disabled={busy}>
            {busy ? 'Чекаємо на пристрій…' : 'Створити passkey'}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
