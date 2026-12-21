import { useCallback, useEffect, useState } from 'preact/hooks';

import { onUnauthorized } from './api/client';
import { getSession } from './api/session';
import type { Session } from './api/session';
import { PlatformContext } from './lib/platform';
import { navigate, useRoute } from './lib/router';
import type { Route } from './lib/router';
import { Login } from './screens/Login';
import { Devices } from './screens/devices/Devices';
import { Journal } from './screens/journal/Journal';
import { Lists } from './screens/lists/Lists';
import { Overview } from './screens/overview/Overview';
import { Settings } from './screens/settings/Settings';
import { Setup } from './screens/Setup';
import { Welcome } from './screens/welcome/Welcome';
import { Shell } from './shell/Shell';
import { Alert } from './ui/Alert';
import { errorText } from './ui/errors';
import { Toasts } from './ui/toast';

type State =
  | { readonly kind: 'loading' }
  | { readonly kind: 'failed'; readonly text: string }
  | { readonly kind: 'ready'; readonly session: Session; readonly notice?: string };

export function App() {
  const [state, setState] = useState<State>({ kind: 'loading' });
  const route = useRoute();

  const load = useCallback(async (notice?: string) => {
    try {
      const session = await getSession();
      setState(notice === undefined ? { kind: 'ready', session } : { kind: 'ready', session, notice });
    } catch (err) {
      setState({ kind: 'failed', text: errorText(err) });
    }
  }, []);

  useEffect(() => {
    void load();
    onUnauthorized(() => void load('Сесія завершилась. Увійдіть знову.'));

    return () => {
      onUnauthorized(null);
    };
  }, [load]);

  switch (state.kind) {
    case 'loading':
      return <main class="center-page" aria-busy="true" />;
    case 'failed':
      return (
        <main class="center-page">
          <div class="card auth-card">
            <Alert tone="error">{state.text}</Alert>
            <button type="button" class="button button-primary" onClick={() => void load()}>
              Спробувати ще раз
            </button>
          </div>
        </main>
      );
    case 'ready':
      break;
  }

  return (
    <PlatformContext.Provider value={state.session.platform}>
      <Screens state={state} route={route} load={load} />
    </PlatformContext.Provider>
  );
}

type ScreensProps = {
  readonly state: Extract<State, { kind: 'ready' }>;
  readonly route: Route;
  readonly load: (notice?: string) => Promise<void>;
};

function Screens({ state, route, load }: ScreensProps) {
  const { session } = state;

  if (session.setupRequired) {
    return (
      <Setup
        minPasswordLength={session.minPasswordLength}
        https={session.https}
        onDone={() => {
          navigate('welcome');
          void load();
        }}
        onAlreadySetUp={() => void load('Пароль уже задано з іншого пристрою — увійдіть з ним.')}
      />
    );
  }

  if (!session.authenticated) {
    return <Login onLoggedIn={() => void load()} {...(state.notice === undefined ? {} : { notice: state.notice })} />;
  }

  if (route === 'welcome') {
    return (
      <>
        <Welcome
          onDone={() => {
            navigate('overview');
          }}
        />
        <Toasts />
      </>
    );
  }

  return (
    <Shell route={route} onLoggedOut={() => void load()}>
      <Screen key={route} route={route} />
    </Shell>
  );
}

function Screen({ route }: { readonly route: Route }) {
  switch (route) {
    case 'overview':
      return <Overview />;
    case 'journal':
      return <Journal />;
    case 'lists':
      return <Lists />;
    case 'devices':
      return <Devices />;
    case 'settings':
      return <Settings />;
    case 'welcome':
      return null;
  }
}
