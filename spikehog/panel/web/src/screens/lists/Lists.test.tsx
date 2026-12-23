import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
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
    expect(screen.getByText('cdn.jsdelivr.net/…/pro.txt')).toBeTruthy();
  });

  it('names the lists the settings of the panel add, and who they apply to', async () => {
    fakeApi({
      'GET /api/rules': ok(rules),
      'GET /api/lists': ok({
        ...listsBody,
        groups: [
          { name: 'doh', sources: ['https://example.com/doh.txt'], entries: 3000, everyone: true, kids: true },
          { name: 'nrd', sources: ['https://example.com/nrd.txt'], everyone: true, kids: true },
        ],
      }),
    });
    page();

    expect((await screen.findByText('Обхід DNS')).closest('li')?.textContent).toContain('Усі пристрої');
    expect(screen.getByText('Нові домени').closest('li')?.textContent).toContain('Усі пристрої');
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

  it('removes a rule and puts it back from the toast', async () => {
    let shown = rules;
    const calls = fakeApi({
      'GET /api/lists': ok(listsBody),
      'GET /api/rules': () => ok(shown),
      'DELETE /api/rules': () => {
        shown = { ...rules, rules: rules.rules.filter((r) => r.domain !== 's.youtube.com') };

        return ok({ rule: null, applied: true });
      },
      'POST /api/rules': () => {
        shown = rules;

        return ok({ rule: { domain: 's.youtube.com', action: 'allow', source: 'panel' }, applied: true });
      },
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Видалити s.youtube.com' }));

    expect(await screen.findByText('Заблоковано на всіх пристроях.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/rules')?.body).toEqual({ domain: 's.youtube.com', action: 'allow' });
    await waitFor(() => {
      expect(screen.queryByText('s.youtube.com')).toBeNull();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Повернути' }));

    expect(await screen.findByText('s.youtube.com')).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/rules')?.body).toEqual({ domain: 's.youtube.com', action: 'allow' });
  });

  it('removes a rule once however fast the button is clicked', async () => {
    const calls = fakeApi({
      'GET /api/lists': ok(listsBody),
      'GET /api/rules': ok(rules),
      'DELETE /api/rules': ok({ rule: null, applied: true }),
    });
    page();

    const remove = await screen.findByRole('button', { name: 'Видалити s.youtube.com' });
    fireEvent.click(remove);
    fireEvent.click(remove);

    expect(await screen.findByText('Заблоковано на всіх пристроях.')).toBeTruthy();
    expect(calls.filter((c) => c.key === 'DELETE /api/rules')).toHaveLength(1);
  });

  it('takes a rule removed elsewhere as removed, without an error', async () => {
    let shown = rules;
    fakeApi({
      'GET /api/lists': ok(listsBody),
      'GET /api/rules': () => ok(shown),
      'DELETE /api/rules': () => {
        shown = { ...rules, rules: rules.rules.filter((r) => r.domain !== 's.youtube.com') };

        return fail(404, 'rule_not_found');
      },
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Видалити s.youtube.com' }));

    await waitFor(() => {
      expect(screen.queryByText('s.youtube.com')).toBeNull();
    });
    expect(screen.queryByText('Не вдалося виконати дію. Спробуйте ще раз.')).toBeNull();
  });
});
