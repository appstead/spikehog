import { ChevronRight, KeyRound } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError, optionalNumber } from '../api/client';
import { setup } from '../api/session';
import type { Session } from '../api/session';
import { rememberLang } from '../lib/language';
import { passwordProblem, passwordStrength, strengthLabel } from '../lib/password';
import { t, tRich } from '../i18n';
import { useCommands } from '../lib/platform';
import { clock } from '../lib/plural';
import type { PasswordProblem } from '../lib/password';
import { Alert } from '../ui/Alert';
import { errorText } from '../ui/errors';
import { SetupHttpsNote } from '../ui/HttpsNote';
import { PasswordField } from '../ui/PasswordField';
import { Wizard } from '../ui/Wizard';

export type SetupProps = {
  readonly minPasswordLength: number;
  /** The panel's HTTPS; null when it is off. */
  readonly https: Session['https'];
  readonly onDone: () => void;
  /** Someone else set the password first: the panel asks for it instead. */
  readonly onAlreadySetUp: () => void;
};

function problemText(p: PasswordProblem, min: number): string {
  switch (p) {
    case 'too_short':
      return `${t('setup.minLength', { count: min })}.`;
    case 'too_long':
      return t('setup.tooLong');
    case 'mismatch':
      return t('setup.mismatch');
  }
}

/** What went wrong, and which field it belongs to, so that field is marked invalid. */
type Problem = { readonly text: string; readonly field: 'code' | 'password' };

/** The failure of a sent setup, as the text the form shows. */
function failureProblem(err: unknown, minPasswordLength: number): Problem {
  if (err instanceof ApiError && err.code === 'bad_setup_code') {
    return { text: t('setup.badCode'), field: 'code' };
  }
  if (err instanceof ApiError && err.code === 'locked') {
    const sec = optionalNumber(err.body, 'retryAfterSec') ?? 60;

    return { text: t('auth.tooMany', { time: clock(sec) }), field: 'code' };
  }
  if (err instanceof ApiError && err.code === 'weak_password') {
    return { text: problemText('too_short', minPasswordLength), field: 'password' };
  }

  return { text: errorText(err), field: 'password' };
}

export function Setup({ minPasswordLength, https, onDone, onAlreadySetUp }: SetupProps) {
  const commands = useCommands();
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [repeat, setRepeat] = useState('');
  const [shownProblem, setShownProblem] = useState<Problem | null>(null);
  const [busy, setBusy] = useState(false);

  const strength = passwordStrength(password, minPasswordLength);

  const submit = async (e: Event) => {
    e.preventDefault();
    // the code is printed in capitals; people retype it in any case and with stray spaces
    const typedCode = code.trim().toUpperCase();
    if (typedCode === '') {
      setShownProblem({ text: t('setup.needCode'), field: 'code' });

      return;
    }
    const problem = passwordProblem(password, repeat, minPasswordLength);
    if (problem !== null) {
      setShownProblem({ text: problemText(problem, minPasswordLength), field: 'password' });

      return;
    }

    setBusy(true);
    try {
      await setup(password, typedCode);
      rememberLang();
      onDone();
    } catch (err) {
      if (err instanceof ApiError && err.code === 'already_set_up') {
        onAlreadySetUp();

        return;
      }
      setShownProblem(failureProblem(err, minPasswordLength));
    } finally {
      setBusy(false);
    }
  };

  const codeInvalid = shownProblem?.field === 'code';

  return (
    <Wizard step={0}>
      <form class="card wizard-card" onSubmit={(e) => void submit(e)} noValidate>
        <div class="wizard-heading">
          <h1>{t('setup.title')}</h1>
          <p>{t('setup.intro')}</p>
        </div>

        {https !== null && <SetupHttpsNote https={https} />}

        <div class="field">
          <label class="field-label" for="setup-code">
            {t('setup.code')}
          </label>
          <div class={codeInvalid ? 'input input-invalid' : 'input'}>
            <KeyRound size={16} aria-hidden="true" />
            <input
              id="setup-code"
              class="mono"
              value={code}
              placeholder="ABCDE-FGHJK"
              autoComplete="off"
              autoCapitalize="characters"
              spellcheck={false}
              autoFocus
              aria-invalid={codeInvalid}
              aria-describedby={codeInvalid ? 'setup-code-hint setup-problem' : 'setup-code-hint'}
              onInput={(e) => {
                setCode(e.currentTarget.value);
                setShownProblem(null);
              }}
            />
          </div>
          <p class="field-hint" id="setup-code-hint">
            {tRich('setup.codeHint', { command: <code>{commands.setupCode}</code> })}
          </p>
        </div>

        <div>
          <PasswordField
            id="new-password"
            label={t('auth.password')}
            value={password}
            onInput={(v) => {
              setPassword(v);
              setShownProblem(null);
            }}
            autoComplete="new-password"
            canReveal
            describedBy="strength"
          />
          <div class={`strength strength-${String(strength)}`} id="strength" aria-live="polite">
            <span class="strength-bars" aria-hidden="true">
              {[1, 2, 3, 4].map((n) => (
                <span key={n} class={n <= strength ? 'strength-bar strength-bar-on' : 'strength-bar'} />
              ))}
            </span>
            <span class="strength-label">{password === '' ? t('setup.minLength', { count: minPasswordLength }) : strengthLabel(strength)}</span>
          </div>
        </div>

        <PasswordField
          id="repeat-password"
          label={t('setup.repeat')}
          value={repeat}
          onInput={(v) => {
            setRepeat(v);
            setShownProblem(null);
          }}
          autoComplete="new-password"
          invalid={shownProblem?.field === 'password'}
          {...(shownProblem?.field === 'password' ? { describedBy: 'setup-problem' } : {})}
        />

        {shownProblem !== null && (
          <Alert tone="error" id="setup-problem">
            {shownProblem.text}
          </Alert>
        )}

        <button class="button button-primary button-block" type="submit" disabled={busy}>
          {busy ? t('setup.busy') : t('setup.next')}
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </form>
      <p class="page-footnote">spikehog · {location.host}</p>
    </Wizard>
  );
}
