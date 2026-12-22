import type { ComponentChildren } from 'preact';
import { Check, Plus, Trash2, Zap } from 'lucide-preact';
import { useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { createToken, listTokens, maxTokenName, maxTokens, revokeToken } from '../../api/tokens';
import type { AccessToken, CreatedToken, TokenScope } from '../../api/tokens';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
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

const scopeChoices: readonly { readonly value: TokenScope; readonly title: Key; readonly text: Key }[] = [
  { value: 'read', title: 'tokens.read', text: 'tokens.readText' },
  {
    value: 'manage',
    title: 'tokens.manage',
    text: 'tokens.manageText',
  },
  {
    value: 'sync',
    title: 'tokens.sync',
    text: 'tokens.syncText',
  },
];

function scopeTitle(scope: TokenScope): string {
  switch (scope) {
    case 'read':
      return t('tokens.read');
    case 'manage':
      return t('tokens.manage');
    case 'sync':
      return t('tokens.sync');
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
      showToast({ tone: 'success', text: t('tokens.revoked', { name: token.name }) });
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
            {t('tokens.off')}
          </p>
        ) : (
          <>
            <div class="setting-row">
              <div>
                <p class="setting-title">{t('tokens.address')}</p>
                <p class="setting-text">{t('tokens.addressText')}</p>
              </div>
              <AddressBox label={t('tokens.address')} address={mcpAddress()} size="small" />
            </div>
            <TokenList
              tokens={state.data}
              onRevoke={(token) => {
                setRevoking(token);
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
          <h2 id="assistants-title">{t('tokens.title')}</h2>
          <p>
            {t('tokens.text')}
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
          {t('tokens.new')}
        </button>
      </div>
      {body}
      <p class="footnote">
        {full
          ? t('tokens.full', { max: maxTokens })
          : t('tokens.once', { max: maxTokens })}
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
          title={t('tokens.revokeConfirm', { name: revoking.name })}
          confirmLabel={t('tokens.revoke')}
          busy={busy}
          onConfirm={() => void revoke(revoking)}
          onCancel={() => {
            setRevoking(null);
          }}
        >
          {t('tokens.revokeText')}
        </ConfirmDialog>
      )}
    </section>
  );
}

function TokenList({ tokens, onRevoke }: { readonly tokens: readonly AccessToken[]; readonly onRevoke: (t: AccessToken) => void }) {
  const now = Date.now();

  return (
    <ul class="token-list" aria-label={t('tokens.list')}>
      {tokens.map((token) => (
        <li key={token.id} class="token-row">
          <div class="token-name">
            <p class="setting-title">{token.name}</p>
            <p class="setting-text">{t('tokens.created', { date: shortDate(token.createdAt) })}</p>
          </div>
          <Badge tone={token.scope === 'manage' ? 'warning' : 'brand'}>{scopeTitle(token.scope)}</Badge>
          <p class="token-used">{token.lastUsedAt === null ? t('tokens.unused') : t('tokens.used', { ago: ago(token.lastUsedAt, now) })}</p>
          <button
            type="button"
            class="button button-danger button-small"
            aria-label={t('tokens.revokeName', { name: token.name })}
            onClick={() => {
              onRevoke(token);
            }}
          >
            {t('tokens.revoke')}
          </button>
        </li>
      ))}
    </ul>
  );
}

function createErrorText(err: unknown): string {
  if (err instanceof ApiError && err.code === 'bad_name') {
    return t('tokens.badName', { max: maxTokenName });
  }
  if (err instanceof ApiError && err.code === 'too_many_tokens') {
    return t('tokens.tooMany', { max: maxTokens });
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
      setProblem(t('tokens.nameIt'));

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
      title={t('tokens.dialog')}
      text={t('tokens.dialogText')}
      busy={busy}
      onClose={onClose}
    >
      <form class="token-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="field">
          <label class="field-label" for="token-name">
            {t('tokens.name')}
          </label>
          <div class={problem === null ? 'input' : 'input input-invalid'}>
            <input
              id="token-name"
              value={name}
              maxLength={maxTokenName}
              placeholder={t('tokens.namePlaceholder')}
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
          <legend class="field-label">{t('tokens.access')}</legend>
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
                    {t(c.title)}
                    {c.value === 'read' && <Badge tone="brand">{t('tokens.recommended')}</Badge>}
                  </span>
                  <span class="choice-text">{t(c.text)}</span>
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
            {t('tokens.cancel')}
          </button>
          <button type="submit" class="button button-primary" disabled={busy}>
            {t('tokens.create')}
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
      title={t('tokens.createdTitle', { name: created.token.name })}
      text={t('tokens.copyNow')}
      busy={false}
      onClose={onClose}
    >
      {created.token.scope === 'sync' ? (
        <div class="token-created">
          <CopyField label={t('tokens.token')} value={created.secret} copied={t('tokens.copied')} />
          <p class="setting-text">
            {t('tokens.syncHint')}
          </p>
          <Alert tone="info">{t('tokens.keepShort')}</Alert>
        </div>
      ) : (
      <div class="token-created">
        <CopyField label={t('tokens.token')} value={created.secret} copied={t('tokens.copied')} />
        <CopyField
          label={t('tokens.claudeCode')}
          value={claudeCommand(address, created.secret)}
          copied={t('tokens.commandCopied')}
          block
        />
        <p class="setting-text">
          {t('tokens.otherClients', { address })}
        </p>
        <Alert tone="info">
          {t('tokens.keep')}
        </Alert>
      </div>
      )}
      <div class="dialog-actions">
        <button type="button" class="button button-primary" autofocus onClick={onClose}>
          {t('tokens.done')}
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
    showToast({ tone: 'info', text: t('tokens.selected') });
  };

  return (
    <div class="field">
      <span class="field-label">{label}</span>
      <div class={block ? 'copy-field copy-field-block' : 'copy-field'}>
        <code ref={text} class="copy-value" aria-label={label}>
          {value}
        </code>
        <button type="button" class="button button-secondary button-small" onClick={() => void copy()}>
          {t('tokens.copy')}
        </button>
      </div>
    </div>
  );
}
