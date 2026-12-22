import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi } from '../../test/fakeApi';
import type { FakeReply } from '../../test/fakeApi';
import { devicesBody, fail, ok, tablet } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { SiteCheckCard } from './SiteCheck';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
  setLang('uk');
});

const page = () =>
  render(
    <>
      <SiteCheckCard />
      <Toasts />
    </>,
  );

const check = (over: Record<string, unknown> = {}) => ({
  domain: 'ads.example',
  device: null,
  blocked: true,
  cause: 'list',
  blockedBy: [{ list: 'ads', rule: 'ads.example' }],
  rules: [],
  ...over,
});

const ask = (domain: string, device = '') => {
  fireEvent.input(screen.getByRole('textbox', { name: 'Адреса сайту' }), { target: { value: domain } });
  if (device !== '') {
    fireEvent.change(screen.getByRole('combobox', { name: 'Пристрій' }), { target: { value: device } });
  }
  fireEvent.click(screen.getByRole('button', { name: 'Перевірити' }));
};

describe('SiteCheckCard', () => {
  it('names the list that blocks a site, and allowing it checks again', async () => {
    const answers: FakeReply[] = [ok(check()), ok(check({ blocked: false, cause: 'allowRule' }))];
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'GET /api/check/site': () => answers.shift() ?? ok(check()),
      'POST /api/rules': ok({ rule: { domain: 'ads.example', action: 'allow', source: 'panel' }, applied: true, devicesMayCacheSec: null }),
    });
    page();
    await screen.findByRole('option', { name: 'Планшет' });

    ask('https://ads.example/x');

    expect(await screen.findByText('ads.example блокує список: Реклама і трекери.')).toBeTruthy();
    expect(screen.getByText('для пристрою без профілю')).toBeTruthy();
    expect(calls.find((c) => c.key.startsWith('GET /api/check/site'))?.key).toBe('GET /api/check/site?domain=https%3A%2F%2Fads.example%2Fx');

    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));

    expect(await screen.findByText('ads.example дозволено вашим правилом, тож списки його не блокують.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/rules')?.body).toEqual({ domain: 'ads.example', action: 'allow' });
  });

  it('gives a kids device more time when its schedule blocks the site', async () => {
    const until = new Date();
    until.setHours(23, 30, 0, 0);
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'GET /api/check/site': ok(
        check({ device: { id: tablet.id, name: 'Планшет', ip: tablet.ip, profile: 'kids' }, cause: 'schedule', blockedBy: [], until: until.toISOString() }),
      ),
      'PUT /api/devices': ok({ id: tablet.id, applied: true, restarting: false }),
    });
    page();
    await screen.findByRole('option', { name: 'Планшет' });

    ask('video.example', tablet.id);

    expect(await screen.findByText('За розкладом на «Планшет» зараз час без інтернету, до 23:30.')).toBeTruthy();
    expect(calls.find((c) => c.key.startsWith('GET /api/check/site'))?.key).toBe(`GET /api/check/site?domain=video.example&device=${tablet.id}`);

    fireEvent.click(screen.getByRole('button', { name: '+30 хв' }));

    expect(await screen.findByText('Додано 30 хв інтернету.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, override: { mode: 'kids', minutes: 30 } });
  });

  it('lifts a pause that keeps a device offline', async () => {
    const until = new Date();
    until.setHours(20, 45, 0, 0);
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'GET /api/check/site': ok(
        check({ device: { id: tablet.id, name: 'Планшет', ip: tablet.ip, profile: 'standard' }, cause: 'pause', blockedBy: [], until: until.toISOString() }),
      ),
      'PUT /api/devices': ok({ id: tablet.id, applied: true, restarting: false }),
    });
    page();
    await screen.findByRole('option', { name: 'Планшет' });

    ask('school.example', tablet.id);

    expect(await screen.findByText('«Планшет» на паузі до 20:45: доти не відкривається жоден сайт.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Відновити' }));

    expect(await screen.findByText('«Планшет» знову в мережі.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, override: { mode: '', minutes: 0 } });
  });

  it('checks a journal row for the device behind its address at once', async () => {
    history.replaceState(null, '', `/lists?check=ads.example&ip=${tablet.addresses[1] ?? ''}`);
    const calls = fakeApi({ 'GET /api/devices': ok(devicesBody()), 'GET /api/check/site': ok(check()) });
    page();

    expect(await screen.findByText('ads.example блокує список: Реклама і трекери.')).toBeTruthy();
    expect(calls.find((c) => c.key.startsWith('GET /api/check/site'))?.key).toBe(`GET /api/check/site?domain=ads.example&device=${tablet.id}`);
    expect(screen.getByRole<HTMLSelectElement>('combobox', { name: 'Пристрій' }).value).toBe(tablet.id);
  });

  it('says what is wrong with the address', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()), 'GET /api/check/site': fail(422, 'too_broad') });
    page();

    ask('com');

    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByText('Заблоковано')).toBeNull();
  });

  it('speaks English', async () => {
    setLang('en');
    fakeApi({ 'GET /api/devices': ok(devicesBody()), 'GET /api/check/site': ok(check({ blocked: false, cause: 'none', blockedBy: [] })) });
    page();

    fireEvent.input(screen.getByRole('textbox', { name: 'Site address' }), { target: { value: 'example.org' } });
    fireEvent.click(screen.getByRole('button', { name: 'Check' }));

    expect(await screen.findByText(/^spikehog does not block ads\.example\./)).toBeTruthy();
    expect(screen.getByText('Not blocked')).toBeTruthy();
  });
});
