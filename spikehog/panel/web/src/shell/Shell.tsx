import type { ComponentChildren } from 'preact';
import { Activity, LayoutDashboard, ListChecks, LogOut, MonitorSmartphone, Moon, SlidersHorizontal, Sun } from 'lucide-preact';
import type { LucideIcon } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { logout } from '../api/session';
import { t } from '../i18n';
import type { Key } from '../i18n';
import { navigate, routePaths } from '../lib/router';
import type { Route } from '../lib/router';
import { effectiveTheme, toggleTheme } from '../lib/theme';
import { useServerLang } from '../lib/language';
import { useNewRelease } from '../lib/release';
import { useStandby } from '../lib/standby';
import { narrowQuery, useMedia } from '../lib/useMedia';
import { Alert } from '../ui/Alert';
import { errorText } from '../ui/errors';
import { Logo } from '../ui/Logo';
import { showToast, Toasts } from '../ui/toast';
import { ProtectionCard } from './ProtectionCard';

const routeKeys: Readonly<Record<Route, Key>> = {
  overview: 'nav.overview',
  journal: 'nav.journal',
  lists: 'nav.lists',
  devices: 'nav.devices',
  settings: 'nav.settings',
  welcome: 'nav.welcome',
};

export const routeTitle = (r: Route): string => t(routeKeys[r]);

const nav: readonly (readonly [Route, LucideIcon])[] = [
  ['overview', LayoutDashboard],
  ['journal', Activity],
  ['lists', ListChecks],
  ['devices', MonitorSmartphone],
  ['settings', SlidersHorizontal],
];

export type ShellProps = {
  readonly route: Route;
  readonly onLoggedOut: () => void;
  readonly children: ComponentChildren;
};

export function Shell({ route, onLoggedOut, children }: ShellProps) {
  const [theme, setTheme] = useState(effectiveTheme);
  const narrow = useMedia(narrowQuery);
  const standby = useStandby();
  const release = useNewRelease();
  useServerLang();

  const leave = async () => {
    try {
      await logout();
    } catch (err) {
      // the session may still be valid on the server: say so, and leave this screen anyway
      showToast({ tone: 'error', text: errorText(err) });
    }
    onLoggedOut();
  };

  const themeButton = (
    <button
      type="button"
      class="icon-button"
      aria-label={theme === 'dark' ? t('shell.lightTheme') : t('shell.darkTheme')}
      onClick={() => {
        setTheme(toggleTheme());
      }}
    >
      {theme === 'dark' ? <Sun size={18} /> : <Moon size={18} />}
    </button>
  );
  const logoutButton = (
    <button type="button" class="icon-button" aria-label={t('shell.logout')} onClick={() => void leave()}>
      <LogOut size={18} />
    </button>
  );

  return (
    <div class={narrow ? 'shell shell-narrow' : 'shell'}>
      <a class="skip-link" href="#main">
        {t('shell.skip')}
      </a>
      {narrow ? (
        <header class="topbar">
          <Logo />
          <div class="topbar-actions">
            {themeButton}
            <NavLink route="settings" current={route} class="icon-button" label={t('nav.settings')}>
              <SlidersHorizontal size={18} aria-hidden="true" />
            </NavLink>
            {logoutButton}
          </div>
        </header>
      ) : (
        <aside class="sidebar">
          <div class="sidebar-brand">
            <Logo />
          </div>
          <nav aria-label={t('shell.sections')}>
            <ul class="nav">
              {nav.map(([r, Icon]) => (
                <li key={r}>
                  <NavLink route={r} current={route} class="nav-item">
                    <Icon size={18} aria-hidden="true" />
                    {routeTitle(r)}
                  </NavLink>
                </li>
              ))}
            </ul>
          </nav>
          <div class="sidebar-spacer" />
          <ProtectionCard />
          <div class="account">
            <span class="account-host">{location.host}</span>
            {themeButton}
            {logoutButton}
          </div>
        </aside>
      )}
      <main class="main" id="main" tabIndex={-1}>
        {release !== null && (
          <Alert tone="info">
            {t('update.updated', { version: release })}{' '}
            <button
              type="button"
              class="link-button"
              onClick={() => {
                location.reload();
              }}
            >
              {t('update.reload')}
            </button>
          </Alert>
        )}
        {standby?.primary != null && (
          <Alert tone="info">{t('shell.standbyBanner', { address: standby.primary.address })}</Alert>
        )}
        {children}
      </main>
      {narrow && (
        <nav class="tabbar" aria-label={t('shell.sections')}>
          {nav
            .filter(([r]) => r !== 'settings')
            .map(([r, Icon]) => (
              <NavLink key={r} route={r} current={route} class="tab">
                <Icon size={22} aria-hidden="true" />
                {routeTitle(r)}
              </NavLink>
            ))}
        </nav>
      )}
      <Toasts />
    </div>
  );
}

type NavLinkProps = {
  readonly route: Route;
  readonly current: Route;
  readonly class: string;
  /** For a link that shows only an icon. */
  readonly label?: string;
  readonly children: ComponentChildren;
};

/** A link to a screen that the router opens in place; a modified click opens it as the browser would. */
function NavLink({ route, current, class: cls, label, children }: NavLinkProps) {
  const active = route === current;

  return (
    <a
      href={routePaths[route]}
      class={active ? `${cls} ${cls}-active` : cls}
      aria-current={active ? 'page' : undefined}
      aria-label={label}
      onClick={(e) => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) {
          return;
        }
        e.preventDefault();
        navigate(route);
      }}
    >
      {children}
    </a>
  );
}
