import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fail, listsBody, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Lists } from './Lists';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const rules = {
  rules: [
    { domain: 's.youtube.com', action: 'allow', source: 'panel', addedAt: '2026-12-14T10:00:00Z' },
    { domain: 'example.org', action: 'allow', source: 'file' },
    { domain: 'samsungacr.com', action: 'block', source: 'panel', addedAt: '2026-12-12T10:00:00Z' },
  ],
  applying: false,
};

const page = () =>
  render(
    <>
      <Lists />
      <Toasts />
    </>,
  );

describe('Lists', () => {
  it('shows the blocklists of config.yml and who they apply to', async () => {
    fakeApi({ 'GET /api/lists': ok(listsBody), 'GET /api/rules': ok(rules) });
    page();

    expect(await screen.findByText('Реклама і трекери')).toBeTruthy();
    expect(screen.getByText('Вміст 18+')).toBeTruthy();
    expect(screen.getByText('Дитячий профіль')).toBeTruthy();
    expect(screen.getByText('cdn.jsdelivr.net/…/pro-onlydomains.txt')).toBeTruthy();
  });

  it('starts a list refresh', async () => {
    const calls = fakeApi({
      'GET /api/lists': ok(listsBody),
      'GET /api/rules': ok(rules),
      'POST /api/lists/refresh': { status: 202, body: { running: true, failed: false } },
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Оновити зараз' }));
    await vi.waitFor(() => {
      expect(calls.some((c) => c.key === 'POST /api/lists/refresh')).toBe(true);
    });
  });

  it('lists my rules by tab, file rules read-only', async () => {
    fakeApi({ 'GET /api/lists': ok(listsBody), 'GET /api/rules': ok(rules) });
    page();

    expect(await screen.findByText('s.youtube.com')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Видалити s.youtube.com' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Видалити example.org' })).toBeNull();
    expect(screen.queryByText('samsungacr.com')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Завжди заблоковані/ }));
    expect(screen.getByText('samsungacr.com')).toBeTruthy();
  });

  it('adds a rule and explains a domain it cannot take', async () => {
    const calls = fakeApi({
      'GET /api/lists': ok(listsBody),
      'GET /api/rules': ok(rules),
      'POST /api/rules': (body) =>
        (body as { domain: string }).domain === 'com'
          ? fail(422, 'too_broad')
          : ok({ rule: { domain: 'ads.example', action: 'block', source: 'panel' }, applied: false }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: /Завжди заблоковані/ }));
    const input = screen.getByPlaceholderText('*.example.com');

    fireEvent.input(input, { target: { value: 'com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));
    expect(await screen.findByText(/Правило надто широке/)).toBeTruthy();

    fireEvent.input(input, { target: { value: 'ads.example' } });
    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));
    expect(await screen.findByText('Збережено. Застосується, щойно spikehog відповість.')).toBeTruthy();
    expect(calls.filter((c) => c.key === 'POST /api/rules').at(-1)?.body).toEqual({ domain: 'ads.example', action: 'block' });
  });
});
