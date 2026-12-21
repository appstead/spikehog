import { ChevronRight, Fingerprint } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError, optionalNumber } from '../api/client';
import { loginWithPasskey } from '../api/passkeys';
import { login } from '../api/session';
import { useCommands } from '../lib/platform';
import { isCancelled, passkeyBlock } from '../lib/webauthn';
import { clock, plural } from '../lib/plural';
import { Alert } from '../ui/Alert';
import { errorText } from '../ui/errors';
import { LogoMark } from '../ui/Logo';
import { passkeyErrorText } from '../ui/passkeyText';
import { PasswordField } from '../ui/PasswordField';

export type LoginProps = { readonly onLoggedIn: () => void; readonly notice?: string };

type Problem =
  | { readonly kind: 'none' }
  | { readonly kind: 'wrong'; readonly attemptsLeft: number }
  | { readonly kind: 'locked'; readonly until: number }
  | { readonly kind: 'failed'; readonly text: string };

export function Login({ onLoggedIn, notice }: LoginProps) {
  const commands = useCommands();
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>({ kind: 'none' });
  const [now, setNow] = useState(() => Date.now());

  const lockedFor = problem.kind === 'locked' ? (problem.until - now) / 1000 : 0;
  const canUsePasskey = passkeyBlock() === null;

  const withPasskey = async () => {
    setBusy(true);
    setProblem({ kind: 'none' });
    try {
      await loginWithPasskey();
      onLoggedIn();
    } catch (err) {
      if (err instanceof ApiError && err.code === 'locked') {
        setNow(Date.now());
        setProblem({ kind: 'locked', until: Date.now() + (optionalNumber(err.body, 'retryAfterSec') ?? 60) * 1000 });
      } else if (!isCancelled(err)) {
        setProblem({ kind: 'failed', text: passkeyErrorText(err) });
      }
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (problem.kind !== 'locked') {
      return undefined;
    }
    const timer = setInterval(() => {
      setNow(Date.now());
    }, 1000);

    return () => {
      clearInterval(timer);
    };
  }, [problem.kind]);

  const submit = async (e: Event) => {
    e.preventDefault();
    if (busy || password === '' || lockedFor > 0) {
      return;
    }

    setBusy(true);
    try {
      const result = await login(password);
      switch (result.kind) {
        case 'ok':
          onLoggedIn();

          return;
        case 'wrong_password':
          setProblem({ kind: 'wrong', attemptsLeft: result.attemptsLeft });
          break;
        case 'locked':
          setNow(Date.now());
          setProblem({ kind: 'locked', until: Date.now() + result.retryAfterSec * 1000 });
          break;
      }
      setPassword('');
    } catch (err) {
      setProblem({ kind: 'failed', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <main class="center-page">
      <div class="glow" aria-hidden="true" />
      <form class="card auth-card" onSubmit={(e) => void submit(e)} noValidate>
        <LogoMark size={56} />
        <div class="auth-heading">
          <h1>Вхід до spikehog</h1>
          <p>Захист домашньої мережі від реклами, трекерів і фішингу</p>
        </div>

        {notice !== undefined && <Alert tone="info">{notice}</Alert>}

        <PasswordField
          id="password"
          label="Пароль"
          value={password}
          onInput={setPassword}
          autoComplete="current-password"
          autoFocus
          canReveal
          invalid={problem.kind === 'wrong'}
          {...(problem.kind === 'none' ? {} : { describedBy: 'login-problem' })}
        />

        {problem.kind === 'wrong' && (
          <Alert tone="error" id="login-problem">
            Неправильний пароль.{' '}
            {problem.attemptsLeft > 0
              ? `Ще ${String(problem.attemptsLeft)} ${plural(problem.attemptsLeft, 'спроба', 'спроби', 'спроб')} — потім вхід заблокується на 1 хвилину.`
              : 'Вхід заблоковано на 1 хвилину.'}
          </Alert>
        )}
        {problem.kind === 'locked' && lockedFor > 0 && (
          <Alert tone="error" id="login-problem">
            Забагато неправильних спроб. Спробуйте через {clock(lockedFor)}.
          </Alert>
        )}
        {problem.kind === 'failed' && (
          <Alert tone="error" id="login-problem">
            {problem.text}
          </Alert>
        )}

        <button class="button button-primary button-block" type="submit" disabled={busy || lockedFor > 0}>
          {busy ? 'Входимо…' : 'Увійти'}
          <ChevronRight size={16} aria-hidden="true" />
        </button>

        {canUsePasskey && (
          <button
            class="button button-secondary button-block"
            type="button"
            disabled={busy || lockedFor > 0}
            onClick={() => void withPasskey()}
          >
            <Fingerprint size={16} aria-hidden="true" />
            Увійти з passkey
          </button>
        )}

        <Alert tone="info">
          Пароль задається під час першого входу. Забули — виконайте на сервері в теці spikehog:{' '}
          <code>{commands.resetPassword}</code>
        </Alert>
      </form>
      <p class="page-footnote">spikehog</p>
    </main>
  );
}
