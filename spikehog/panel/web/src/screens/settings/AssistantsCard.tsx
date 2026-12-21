import type { ComponentChildren } from 'preact';
import { Check, Plus, Trash2, Zap } from 'lucide-preact';
import { useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { createToken, listTokens, maxTokenName, maxTokens, revokeToken } from '../../api/tokens';
import type { AccessToken, CreatedToken, TokenScope } from '../../api/tokens';
import { ago, shortDate } from '../../lib/format';
import { copyText, selectText } from '../../lib/clipboard';
import { useLoad } from '../../lib/useLoad';
import { AddressBox } from '../../ui/AddressBox';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { Dialog } from '../../ui/Dialog';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { showToast } from '../../ui/toast';

const scopeChoices: readonly { readonly value: TokenScope; readonly title: string; readonly text: string }[] = [
  { value: 'read', title: 'Читання', text: 'Статистика, журнал, пристрої, списки й налаштування. Нічого не змінює.' },
  {
    value: 'manage',
    title: 'Керування',
    text: 'Ще й пауза, дозвіл і блокування доменів, профілі пристроїв, оновлення списків і налаштування DNS.',
  },
  {
    value: 'sync',
    title: 'Резервний сервер',
    text: 'Для другого spikehog: він копіює звідси правила, пристрої й налаштування DNS. Більше нічого не бачить.',
  },
];

function scopeTitle(scope: TokenScope): string {
  switch (scope) {
    case 'read':
      return 'Читання';
    case 'manage':
      return 'Керування';
    case 'sync':
      return 'Резервний сервер';
    default: {
      const unknown: never = scope;

      return unknown;
    }
  }
}

/** The address assistants connect to: the panel's own, as the browser reached it. */
function mcpAddress(): string {
  return `${window.location.origin}/mcp`;
}

/** The ready command for Claude Code; the secret is the whole Bearer value. */
function claudeCommand(address: string, secret: string): string {
  return `claude mcp add --transport http spikehog ${address} --header "Authorization: Bearer ${secret}"`;
}

/** Settings → access for AI assistants: the tokens they use instead of the password, over /mcp. */
export function AssistantsCard() {
  const [state, reload, replace] = useLoad(listTokens);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<CreatedToken | null>(null);
  const [revoking, setRevoking] = useState<AccessToken | null>(null);
  const [busy, setBusy] = useState(false);
  const full = state.kind === 'ok' && state.data.length >= maxTokens;

  const revoke = async (token: AccessToken) => {
    setBusy(true);
    try {
      replace(await revokeToken(token.id));
      showToast({ tone: 'success', text: `Токен «${token.name}» відкликано` });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'token_not_found') {
        reload();
      } else {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
      setRevoking(null);
    }
  };

  let body: ComponentChildren;
  switch (state.kind) {
    case 'loading':
      body = <Skeleton height={120} />;
      break;
    case 'error':
      body = <LoadError text={errorText(state.error)} onRetry={reload} />;
      break;
    case 'ok':
      body =
        state.data.length === 0 ? (
          <p class="setting-text">
            Вимкнено: поки немає жодного токена, адреса /mcp не відповідає. Створіть токен, щоб Claude міг пояснити, чому
            не відкривається сайт, і показати статистику мережі.
          </p>
        ) : (
          <>
            <div class="setting-row">
              <div>
                <p class="setting-title">Адреса для асистента</p>
                <p class="setting-text">Вкажіть її в асистенті разом із токеном.</p>
              </div>
              <AddressBox label="Адреса для асистента" address={mcpAddress()} size="small" />
            </div>
            <TokenList
              tokens={state.data}
              onRevoke={(t) => {
                setRevoking(t);
              }}
            />
          </>
        );
      break;
  }

  return (
    <section class="card panel-card" aria-labelledby="assistants-title">
      <div class="card-head">
        <div>
          <h2 id="assistants-title">Доступ для AI-асистентів</h2>
          <p>
            Claude та інші асистенти можуть відповідати на питання про вашу мережу, а з доступом «Керування» — ще й
            ставити паузу та змінювати правила.
          </p>
        </div>
        <button
          type="button"
          class="button button-primary"
          disabled={state.kind !== 'ok' || full}
          onClick={() => {
            setCreating(true);
          }}
        >
          <Plus size={16} aria-hidden="true" />
          Новий токен
        </button>
      </div>
      {body}
      <p class="footnote">
        {full
          ? `Це максимум — ${String(maxTokens)} токенів. Щоб додати новий, відкличте той, що вже не потрібен.`
          : `Токен показується лише один раз: spikehog зберігає тільки його відбиток. До ${String(maxTokens)} токенів.`}
      </p>
      {creating && (
        <CreateTokenDialog
          onCreated={(c) => {
            setCreating(false);
            setCreated(c);
            reload();
          }}
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
      {created !== null && (
        <CreatedTokenDialog
          created={created}
          onClose={() => {
            setCreated(null);
          }}
        />
      )}
      {revoking !== null && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title={`Відкликати «${revoking.name}»?`}
          confirmLabel="Відкликати"
          busy={busy}
          onConfirm={() => void revoke(revoking)}
          onCancel={() => {
            setRevoking(null);
          }}
        >
          Асистент одразу втратить доступ до spikehog. Щоб підключити його знову, знадобиться новий токен.
        </ConfirmDialog>
      )}
    </section>
  );
}

function TokenList({ tokens, onRevoke }: { readonly tokens: readonly AccessToken[]; readonly onRevoke: (t: AccessToken) => void }) {
  const now = Date.now();

  return (
    <ul class="token-list" aria-label="Токени">
      {tokens.map((t) => (
        <li key={t.id} class="token-row">
          <div class="token-name">
            <p class="setting-title">{t.name}</p>
            <p class="setting-text">Створено {shortDate(t.createdAt)}</p>
          </div>
          <Badge tone={t.scope === 'manage' ? 'warning' : 'brand'}>{scopeTitle(t.scope)}</Badge>
          <p class="token-used">{t.lastUsedAt === null ? 'Ще не використовувався' : `Використано ${ago(t.lastUsedAt, now)}`}</p>
          <button
            type="button"
            class="button button-danger button-small"
            aria-label={`Відкликати «${t.name}»`}
            onClick={() => {
              onRevoke(t);
            }}
          >
            Відкликати
          </button>
        </li>
      ))}
    </ul>
  );
}

function createErrorText(err: unknown): string {
  if (err instanceof ApiError && err.code === 'bad_name') {
    return `Назва — від 1 до ${String(maxTokenName)} символів.`;
  }
  if (err instanceof ApiError && err.code === 'too_many_tokens') {
    return `Можна мати до ${String(maxTokens)} токенів. Відкличте той, що вже не потрібен.`;
  }

  return errorText(err);
}

function CreateTokenDialog({ onCreated, onClose }: { readonly onCreated: (c: CreatedToken) => void; readonly onClose: () => void }) {
  const [name, setName] = useState('');
  const [scope, setScope] = useState<TokenScope>('read');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    if (name.trim() === '') {
      setProblem('Дайте токену назву, щоб потім знати, який відкликати.');

      return;
    }

    setBusy(true);
    try {
      onCreated(await createToken(name.trim(), scope));
    } catch (err) {
      setProblem(createErrorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      icon={<Zap size={20} />}
      tone="brand"
      title="Новий токен для асистента"
      text="Асистент підключається до spikehog з цим токеном замість пароля."
      busy={busy}
      onClose={onClose}
    >
      <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="field">
          <label class="field-label" for="token-name">
            Назва
          </label>
          <div class={problem === null ? 'input' : 'input input-invalid'}>
            <input
              id="token-name"
              value={name}
              maxLength={maxTokenName}
              placeholder="Claude Code · ноутбук"
              autoFocus
              aria-invalid={problem !== null}
              aria-describedby={problem === null ? undefined : 'token-problem'}
              onInput={(e) => {
                setName(e.currentTarget.value);
                setProblem(null);
              }}
            />
          </div>
        </div>
        <fieldset class="token-scope">
          <legend class="field-label">Доступ</legend>
          <div class="choice-list">
            {scopeChoices.map((c) => (
              <label key={c.value} class={scope === c.value ? 'choice choice-on' : 'choice'}>
                <input
                  type="radio"
                  name="token-scope"
                  value={c.value}
                  checked={scope === c.value}
                  onChange={() => {
                    setScope(c.value);
                  }}
                />
                <span>
                  <span class="choice-title">
                    {c.title}
                    {c.value === 'read' && <Badge tone="brand">Рекомендовано</Badge>}
                  </span>
                  <span class="choice-text">{c.text}</span>
                </span>
              </label>
            ))}
          </div>
        </fieldset>
        {problem !== null && (
          <Alert tone="error" id="token-problem">
            {problem}
          </Alert>
        )}
        <div class="dialog-actions">
          <button type="button" class="button button-secondary" disabled={busy} onClick={onClose}>
            Скасувати
          </button>
          <button type="submit" class="button button-primary" disabled={busy}>
            Створити токен
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function CreatedTokenDialog({ created, onClose }: { readonly created: CreatedToken; readonly onClose: () => void }) {
  const address = mcpAddress();

  return (
    <Dialog
      icon={<Check size={20} />}
      tone="allowed"
      title={`Токен «${created.token.name}» створено`}
      text="Скопіюйте його зараз: spikehog зберігає лише відбиток токена й показати його ще раз не зможе."
      busy={false}
      onClose={onClose}
    >
      {created.token.scope === 'sync' ? (
        <div class="token-created">
          <CopyField label="Токен" value={created.secret} copied="Токен скопійовано" />
          <p class="setting-text">
            На другому spikehog відкрийте Налаштування → Резервний сервер і вставте адресу цього spikehog та токен.
          </p>
          <Alert tone="info">Тримайте токен як пароль. Загубили — відкличте й створіть новий.</Alert>
        </div>
      ) : (
      <div class="token-created">
        <CopyField label="Токен" value={created.secret} copied="Токен скопійовано" />
        <CopyField
          label="Підключити Claude Code"
          value={claudeCommand(address, created.secret)}
          copied="Команду скопійовано"
          block
        />
        <p class="setting-text">
          Claude Desktop та інші клієнти: адреса {address} і заголовок Authorization: Bearer з цим токеном.
        </p>
        <Alert tone="info">
          Тримайте токен як пароль: не публікуйте його й не надсилайте в чати. Загубили — відкличте й створіть новий.
        </Alert>
      </div>
      )}
      <div class="dialog-actions">
        <button type="button" class="button button-primary" autofocus onClick={onClose}>
          Готово
        </button>
      </div>
    </Dialog>
  );
}

type CopyFieldProps = {
  readonly label: string;
  readonly value: string;
  /** The toast after a copy. */
  readonly copied: string;
  /** A command on several lines rather than one value. */
  readonly block?: boolean;
};

/** A value to copy once; where the browser refuses to copy, it is selected for the user to copy. */
function CopyField({ label, value, copied, block = false }: CopyFieldProps) {
  const text = useRef<HTMLElement>(null);

  const copy = async () => {
    if (await copyText(value)) {
      showToast({ tone: 'success', text: copied });

      return;
    }
    if (text.current !== null) {
      selectText(text.current);
    }
    showToast({ tone: 'info', text: 'Виділено — скопіюйте: Ctrl+C або ⌘C.' });
  };

  return (
    <div class="field">
      <span class="field-label">{label}</span>
      <div class={block ? 'copy-field copy-field-block' : 'copy-field'}>
        <code ref={text} class="copy-value" aria-label={label}>
          {value}
        </code>
        <button type="button" class="button button-secondary button-small" onClick={() => void copy()}>
          Копіювати
        </button>
      </div>
    </div>
  );
}
