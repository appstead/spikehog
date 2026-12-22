import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi } from '../../test/fakeApi';
import { ok } from '../../test/fixtures';
import { Login } from '../Login';
import { LanguageCard } from './LanguageCard';

const prefs = { hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: false };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setLang('uk');
  localStorage.clear();
});

describe('LanguageCard', () => {
  it('saves English for the panel and its messages, and reloads in it', async () => {
    const reload = vi.fn();
    vi.stubGlobal('location', { host: location.host, origin: location.origin, pathname: location.pathname, reload });
    const calls = fakeApi({
      'GET /api/preferences': ok(prefs),
      'PUT /api/preferences': ok({ ...prefs, language: 'en' }),
    });
    render(<LanguageCard />);

    const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Мова інтерфейсу' });
    expect(select.value).toBe('uk');
    fireEvent.change(select, { target: { value: 'en' } });

    await waitFor(() => {
      expect(reload).toHaveBeenCalled();
    });
    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({ ...prefs, language: 'en' });
    expect(localStorage.getItem('spikehog.lang')).toBe('en');
  });
});

describe('the panel in English', () => {
  it('speaks English throughout a screen', () => {
    setLang('en');
    render(<Login onLoggedIn={() => undefined} />);

    expect(screen.getByRole('heading', { name: 'Log in to spikehog' })).toBeTruthy();
    expect(screen.getByRole('button', { name: /^Log in$/ })).toBeTruthy();
    expect(screen.getByLabelText('Password')).toBeTruthy();
  });
});
