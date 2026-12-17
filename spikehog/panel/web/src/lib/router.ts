import { useEffect, useState } from 'preact/hooks';

export type Route = 'overview' | 'journal' | 'lists' | 'devices' | 'settings' | 'welcome';

export const routePaths: Readonly<Record<Route, string>> = {
  overview: '/',
  journal: '/journal',
  lists: '/lists',
  devices: '/devices',
  settings: '/settings',
  welcome: '/welcome',
};

/** Maps a URL path to a screen; unknown paths show the overview. */
export function routeFromPath(path: string): Route {
  const clean = path.replace(/\/+$/, '') || '/';
  for (const [route, p] of Object.entries(routePaths) as [Route, string][]) {
    if (p === clean) {
      return route;
    }
  }

  return 'overview';
}

const changed = 'spikehog:navigate';

/** Opens a screen; params become its query string (the journal's device filter, for one). */
export function navigate(route: Route, params: Readonly<Record<string, string>> = {}): void {
  const query = new URLSearchParams(params).toString();
  const url = query === '' ? routePaths[route] : `${routePaths[route]}?${query}`;
  if (`${location.pathname}${location.search}` === url) {
    return;
  }

  history.pushState(null, '', url);
  dispatchEvent(new Event(changed));
}

/** The current screen, following links and the browser's back and forward buttons. */
export function useRoute(): Route {
  const [route, setRoute] = useState(() => routeFromPath(location.pathname));

  useEffect(() => {
    const update = () => {
      setRoute(routeFromPath(location.pathname));
    };
    addEventListener('popstate', update);
    addEventListener(changed, update);

    return () => {
      removeEventListener('popstate', update);
      removeEventListener(changed, update);
    };
  }, []);

  return route;
}

/** A query parameter of the current URL, or null. */
export function queryParam(name: string): string | null {
  return new URLSearchParams(location.search).get(name);
}

/** Replaces the query string without a new history entry (filters that the URL keeps). */
export function replaceQuery(params: Readonly<Record<string, string | null>>): void {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== null && v !== '') {
      p.set(k, v);
    }
  }
  const query = p.toString();
  history.replaceState(null, '', query === '' ? location.pathname : `${location.pathname}?${query}`);
}
