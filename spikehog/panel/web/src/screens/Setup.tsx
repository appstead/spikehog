import { ChevronRight } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { setup } from '../api/session';
import { passwordProblem, passwordStrength, strengthLabel } from '../lib/password';
import type { PasswordProblem } from '../lib/password';
import { Alert } from '../ui/Alert';
import { errorText } from '../ui/errors';
import { PasswordField } from '../ui/PasswordField';
import { Wizard } from '../ui/Wizard';

export type SetupProps = {
  readonly minPasswordLength: number;
  readonly onDone: () => void;
  /** Someone else set the password first: the panel asks for it instead. */
  readonly onAlreadySetUp: () => void;
};

function problemText(p: PasswordProblem, min: number): string {
  switch (p) {
    case 'too_short':
      return `Щонайменше ${String(min)} символів.`;
    case 'too_long':
      return 'Задовгий пароль: до 72 байтів (близько 36 літер кирилицею).';
    case 'mismatch':
      return 'Паролі не збігаються.';
  }
}

export function Setup({ minPasswordLength, onDone, onAlreadySetUp }: SetupProps) {
  const [password, setPassword] = useState('');
  const [repeat, setRepeat] = useState('');
  const [shownProblem, setShownProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const strength = passwordStrength(password, minPasswordLength);

  const submit = async (e: Event) => {
    e.preventDefault();
    const problem = passwordProblem(password, repeat, minPasswordLength);
    if (problem !== null) {
      setShownProblem(problemText(problem, minPasswordLength));

      return;
    }

    setBusy(true);
    try {
      await setup(password);
      onDone();
    } catch (err) {
      if (err instanceof ApiError && err.code === 'already_set_up') {
        onAlreadySetUp();

        return;
      }
      setShownProblem(
        err instanceof ApiError && err.code === 'weak_password'
          ? problemText('too_short', minPasswordLength)
          : errorText(err),
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <Wizard step={0}>
      <form class="card wizard-card" onSubmit={(e) => void submit(e)} noValidate>
        <div class="wizard-heading">
          <h1>Вітаємо! Захистимо вашу мережу за 3 кроки</h1>
          <p>
            Спершу придумайте пароль до панелі. Блокування працює і без входу — пароль потрібен, щоб ніхто інший не
            змінив налаштування.
          </p>
        </div>

        <div>
          <PasswordField
            id="new-password"
            label="Пароль"
            value={password}
            onInput={(v) => {
              setPassword(v);
              setShownProblem(null);
            }}
            autoComplete="new-password"
            autoFocus
            canReveal
            describedBy="strength"
          />
          <div class={`strength strength-${String(strength)}`} id="strength" aria-live="polite">
            <span class="strength-bars" aria-hidden="true">
              {[1, 2, 3, 4].map((n) => (
                <span key={n} class={n <= strength ? 'strength-bar strength-bar-on' : 'strength-bar'} />
              ))}
            </span>
            <span class="strength-label">{password === '' ? `Щонайменше ${String(minPasswordLength)} символів` : strengthLabel[strength]}</span>
          </div>
        </div>

        <PasswordField
          id="repeat-password"
          label="Повторіть пароль"
          value={repeat}
          onInput={(v) => {
            setRepeat(v);
            setShownProblem(null);
          }}
          autoComplete="new-password"
          invalid={shownProblem !== null}
          {...(shownProblem === null ? {} : { describedBy: 'setup-problem' })}
        />

        {shownProblem !== null && (
          <Alert tone="error" id="setup-problem">
            {shownProblem}
          </Alert>
        )}

        <button class="button button-primary button-block" type="submit" disabled={busy}>
          {busy ? 'Зберігаємо…' : 'Далі'}
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </form>
      <p class="page-footnote">spikehog · {location.host}</p>
    </Wizard>
  );
}
