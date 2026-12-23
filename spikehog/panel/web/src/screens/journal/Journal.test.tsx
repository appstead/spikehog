import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi } from '../../test/fakeApi';
import type { FakeReply } from '../../test/fakeApi';
import { allowedEntry, blockedEntry, devicesBody, fail, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Journal } from './Journal';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
  history.replaceState(null, '', '/');
  setLang('uk');
});

/** A journal entry with the given id, logged at the given time (epoch ms, now by default). */
const entry = (id: number, time = Date.now()) => ({ ...allowedEntry, id, domain: `d${String(id)}.example`, time: new Date(time).toISOString() });

/** A page of entries from newest down to oldest id, both inclusive. */
const ids = (newest: number, oldest: number) => Array.from({ length: newest - oldest + 1 }, (_, i) => entry(newest - i));

/** Lets the fake answers and the renders they cause run, without moving the clock. */
const settle = () => vi.advanceTimersByTimeAsync(0);

const livePollMs = 5000;
// a hundred renders of hundreds of rows: 2 s on a fast machine, past vitest's 5 s on a busy CI runner
const manyRendersTimeout = 30_000;
const listURL = 'GET /api/queries?window=24h&status=all';

function rows(): string[] {
  return screen.queryAllByRole('button', { name: /^d\d+\.example$/ }).map((b) => b.textContent);
}

/** A reply that waits until the test lets it go. */
function held(): { readonly reply: Promise<FakeReply>; readonly release: (r: FakeReply) => void } {
  let release: (r: FakeReply) => void = () => undefined;
  const reply = new Promise<FakeReply>((resolve) => {
    release = resolve;
  });

  return { reply, release };
}

const routes = () => ({
  'GET /api/queries': ok({ items: [blockedEntry, allowedEntry], nextCursor: '41' }),
  'GET /api/queries/counts': ok({ all: 120, blocked: 30, threats: 2, allowed: 90 }),
  'GET /api/devices': ok(devicesBody()),
  'GET /api/preferences': ok({ hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: false }),
});

const page = () =>
  render(
    <>
      <Journal />
      <Toasts />
    </>,
  );

describe('Journal', () => {
  it('lists queries with their device and outcome', async () => {
    fakeApi(routes());
    page();

    expect(await screen.findByText('googleads.g.doubleclick.net')).toBeTruthy();
    expect(screen.getByText('Заблоковано · Реклама')).toBeTruthy();
    expect(screen.getByText('З кешу')).toBeTruthy();
    // the device list names the address the log has only as an IP
    expect(within(screen.getByRole('table')).getByText('android-5f1c')).toBeTruthy();
    expect(screen.getByText(/Показано 2 найновіших із 120/)).toBeTruthy();
  });

  it('speaks English, list names and the reason for a block included', async () => {
    setLang('en');
    fakeApi(routes());
    page();

    expect(await screen.findByText('Blocked · Ads')).toBeTruthy();
    expect(screen.getByText('From the cache')).toBeTruthy();
    expect(screen.getByText(/Showing the newest 2 of 120 in the last day/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: blockedEntry.domain }));
    expect(screen.getByText('Why it was blocked')).toBeTruthy();
    expect(screen.getByText(/list “Ads and trackers”/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Allow for every device/ })).toBeTruthy();
  });

  it('shows device names without addresses when the preference hides them', async () => {
    fakeApi({
      ...routes(),
      'GET /api/devices': ok(devicesBody({ devices: [] })),
      'GET /api/queries': ok({ items: [blockedEntry, { ...allowedEntry, clientName: allowedEntry.clientIp }], nextCursor: null }),
      'GET /api/preferences': ok({ hideAddresses: true, httpsOnly: false, hsts: false, updateCheckOff: false }),
    });
    page();

    const table = await screen.findByRole('table');
    expect(within(table).getByText('Планшет')).toBeTruthy();
    expect(within(table).getByText('Пристрій без назви')).toBeTruthy();
    expect(document.body.innerHTML).not.toContain(allowedEntry.clientIp);
    expect(document.body.innerHTML).not.toContain(blockedEntry.clientIp);

    fireEvent.click(screen.getByRole('button', { name: allowedEntry.domain }));
    expect(screen.getByText(/Запит від «Пристрій без назви» пройшов/)).toBeTruthy();
  });

  it('explains a block and allows the domain for every device', async () => {
    const calls = fakeApi({
      ...routes(),
      'POST /api/rules': ok({ rule: { domain: blockedEntry.domain, action: 'allow', source: 'panel' }, applied: true, devicesMayCacheSec: 60 }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    expect(screen.getByText('*.doubleclick.net')).toBeTruthy();
    expect(screen.getByText(/список «Реклама і трекери»/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));

    expect(await screen.findByText(/Розблоковано\. На пристроях запрацює протягом 1 хвилину/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/rules')?.body).toEqual({ domain: blockedEntry.domain, action: 'allow' });
    expect(screen.getByRole('button', { name: 'Скасувати' })).toBeTruthy();
  });

  it('tells the type and the response time in the details, for screens too narrow for their columns', async () => {
    fakeApi({ ...routes(), 'GET /api/queries': ok({ items: [{ ...allowedEntry, type: 'HTTPS', durationMs: 28 }], nextCursor: null }) });
    page();

    fireEvent.click(await screen.findByRole('button', { name: allowedEntry.domain }));

    expect(screen.getByText('Тип: HTTPS · Час відповіді: 28 мс')).toBeTruthy();
  });

  it('opens the site check for a blocked row, with its domain and device address', async () => {
    fakeApi(routes());
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити зараз' }));

    expect(location.pathname).toBe('/lists');
    expect(new URLSearchParams(location.search).get('check')).toBe(blockedEntry.domain);
    expect(new URLSearchParams(location.search).get('ip')).toBe(blockedEntry.clientIp);
    history.replaceState(null, '', '/');
  });

  it('allows a name an iot device was refused for that device alone', async () => {
    const iotBlock = {
      ...blockedEntry, domain: 'firmware.samsung.com', reason: 'BLOCKED (iot: firmware.samsung.com)',
      blockedBy: [{ list: 'iot', rule: 'firmware.samsung.com' }],
    };
    const calls = fakeApi({
      ...routes(),
      'GET /api/queries': ok({ items: [iotBlock], nextCursor: null }),
      'POST /api/iot/allow': ok({ id: 'a1b2c3d4e5f6', domain: iotBlock.domain, applied: true }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'firmware.samsung.com' }));
    expect(screen.getByText(/має профіль IoT/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Дозволити для всіх пристроїв' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для цього пристрою' }));

    expect(await screen.findByText(/firmware\.samsung\.com додано до списку/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/iot/allow')?.body).toEqual({
      client: iotBlock.clientIp, domain: iotBlock.domain,
    });
  });

  it('names a newly registered domain and lets it be allowed for everyone', async () => {
    const nrdBlock = {
      ...blockedEntry, domain: 'brand-new-shop.com', reason: 'BLOCKED (nrd)',
      blockedBy: [{ list: 'nrd', rule: 'brand-new-shop.com' }],
    };
    const calls = fakeApi({
      ...routes(),
      'GET /api/queries': ok({ items: [nrdBlock], nextCursor: null }),
      'POST /api/rules': ok({ domain: nrdBlock.domain, action: 'allow', applied: true }),
    });
    page();

    expect(await screen.findByText('Заблоковано · новий домен')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'brand-new-shop.com' }));
    expect(screen.getByText(/зареєстрували менше ніж тиждень тому/)).toBeTruthy();
    expect(screen.getByText(/список «Нові домени»/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));

    await vi.waitFor(() => {
      expect(calls.find((c) => c.key === 'POST /api/rules')?.body).toEqual({ domain: nrdBlock.domain, action: 'allow' });
    });
  });

  it('holds the list still while a row is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls = fakeApi(routes());
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    expect(screen.getByText('Чекає, поки рядок відкрито')).toBeTruthy();
    const before = calls.length;
    await vi.advanceTimersByTimeAsync(12_000);
    expect(calls.length).toBe(before);

    fireEvent.click(screen.getByRole('button', { name: 'googleads.g.doubleclick.net' }));
    await vi.advanceTimersByTimeAsync(6000);
    expect(calls.length).toBeGreaterThan(before);
    vi.useRealTimers();
  });

  it('takes its filters from the URL and keeps them there', async () => {
    history.replaceState(null, '', '/journal?client=192.168.0.131&status=threats');
    const calls = fakeApi(routes());
    page();

    await screen.findByText('googleads.g.doubleclick.net');
    const list = calls.find((c) => c.key.startsWith('GET /api/queries?'));
    expect(list?.key).toContain('client=192.168.0.131');
    expect(list?.key).toContain('status=threats');
    expect(screen.getByRole('button', { name: /Загрози/ }).getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(screen.getByRole('button', { name: /Заблоковані/ }));
    expect(location.search).toContain('status=blocked');
  });

  it('says so when the log cannot be read', async () => {
    fakeApi({ ...routes(), 'GET /api/queries': fail(503, 'querylog_unavailable') });
    page();

    expect(await screen.findByText(/Журнал зараз не читається/)).toBeTruthy();
  });

  it('keeps only the newest 500 rows in live mode and goes on loading from the last one kept', async () => {
    vi.useFakeTimers();
    let top = 100;
    // like the panel: the newest page of 50, and a cursor to the older entries
    const calls = fakeApi({
      ...routes(),
      [listURL]: () => ok({ items: ids(top, top - 49), nextCursor: String(top - 49) }),
      'GET /api/queries': ok({ items: [], nextCursor: null }),
    });
    page();
    await settle();

    for (let tick = 0; tick < 100; tick++) {
      top += 10;
      await vi.advanceTimersByTimeAsync(livePollMs);
    }

    const shown = rows();
    expect(shown).toHaveLength(500);
    expect(shown[0]).toBe('d1100.example');
    expect(shown.at(-1)).toBe('d601.example');

    fireEvent.click(screen.getByRole('button', { name: 'Завантажити ще' }));
    await settle();
    expect(calls.at(-1)?.key).toBe(`${listURL}&cursor=601`);
  }, manyRendersTimeout);

  it('adds the older page even when a live update lands while it loads', async () => {
    vi.useFakeTimers();
    const older = held();
    let live = false;
    fakeApi({
      ...routes(),
      [listURL]: () => ok(live ? { items: ids(43, 41), nextCursor: '41' } : { items: ids(42, 41), nextCursor: '41' }),
      [`${listURL}&cursor=41`]: () => older.reply,
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('button', { name: 'Завантажити ще' }));
    live = true;
    await vi.advanceTimersByTimeAsync(livePollMs);
    expect(rows()).toEqual(['d43.example', 'd42.example', 'd41.example']);

    older.release(ok({ items: ids(40, 39), nextCursor: '39' }));
    await settle();

    expect(rows()).toEqual(['d43.example', 'd42.example', 'd41.example', 'd40.example', 'd39.example']);
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Завантажити ще' }).disabled).toBe(false);
  });

  it('puts new entries on top of the list in live mode', async () => {
    vi.useFakeTimers();
    let top = 42;
    fakeApi({ ...routes(), [listURL]: () => ok({ items: ids(top, 41), nextCursor: null }) });
    page();
    await settle();

    top = 44;
    await vi.advanceTimersByTimeAsync(livePollMs);

    expect(rows()).toEqual(['d44.example', 'd43.example', 'd42.example', 'd41.example']);
  });

  it('starts over from the newest page when a live update is all new, as entries may be missing between', async () => {
    vi.useFakeTimers();
    let live = false;
    fakeApi({
      ...routes(),
      [listURL]: () => ok(live ? { items: ids(95, 93), nextCursor: '93' } : { items: ids(42, 41), nextCursor: '41' }),
    });
    page();
    await settle();

    live = true;
    await vi.advanceTimersByTimeAsync(livePollMs);

    expect(rows()).toEqual(['d95.example', 'd94.example', 'd93.example']);
  });

  it('starts over when the log was cleared and its ids begin again below the shown ones', async () => {
    vi.useFakeTimers();
    let cleared = false;
    fakeApi({
      ...routes(),
      [listURL]: () => ok(cleared ? { items: ids(3, 1), nextCursor: null } : { items: ids(42, 41), nextCursor: '41' }),
    });
    page();
    await settle();

    cleared = true;
    await vi.advanceTimersByTimeAsync(livePollMs);

    expect(rows()).toEqual(['d3.example', 'd2.example', 'd1.example']);
  });

  it('dates rows that are not from today and keeps the whole time at hand', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 11, 18, 10, 0, 0));
    const today = new Date(2026, 11, 18, 9, 5, 7).getTime();
    const yesterday = new Date(2026, 11, 17, 23, 50, 12).getTime();
    fakeApi({ ...routes(), 'GET /api/queries': ok({ items: [entry(2, today), entry(1, yesterday)], nextCursor: null }) });
    page();
    await settle();

    const times = screen.getAllByRole('row').flatMap((r) => Array.from(r.querySelectorAll('time')));
    expect(times.map((t) => t.textContent)).toEqual(['09:05:07', 'вчора 23:50']);
    expect(times[1]?.getAttribute('dateTime')).toBe(new Date(yesterday).toISOString());
    expect(times[1]?.getAttribute('title')?.replace(/\s/g, ' ')).toBe('17 груд. 2026 р., 23:50:12');
  });

  it('shows every device when a link names a client by something other than an address', async () => {
    history.replaceState(null, '', '/journal?client=tv');
    const calls = fakeApi(routes());
    page();

    await screen.findByText('googleads.g.doubleclick.net');
    expect(calls.find((c) => c.key.startsWith('GET /api/queries?'))?.key).not.toContain('client=');
    expect(screen.getByRole<HTMLSelectElement>('combobox', { name: 'Пристрій' }).value).toBe('');
  });

  it('offers to reset a filter the panel refuses', async () => {
    history.replaceState(null, '', '/journal?client=1:2');
    fakeApi({
      ...routes(),
      'GET /api/queries': (_, key) => (key.includes('client=') ? fail(422, 'bad_filter') : ok({ items: [blockedEntry], nextCursor: null })),
      'GET /api/queries/counts': (_, key) => (key.includes('client=') ? fail(422, 'bad_filter') : ok({ all: 1, blocked: 1, threats: 0, allowed: 0 })),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Скинути фільтри' }));

    expect(await screen.findByText('googleads.g.doubleclick.net')).toBeTruthy();
    expect(location.search).not.toContain('client=');
  });

  it('shows the answers of a server slower than the live interval, one request at a time', async () => {
    vi.useFakeTimers();
    const first = held();
    const calls = fakeApi({ ...routes(), [listURL]: () => first.reply });
    page();

    await vi.advanceTimersByTimeAsync(2.5 * livePollMs);
    expect(calls.filter((c) => c.key === listURL)).toHaveLength(1);

    first.release(ok({ items: ids(42, 41), nextCursor: null }));
    await settle();
    expect(rows()).toEqual(['d42.example', 'd41.example']);
  });

  it('says that the first load failed even when live ticks passed meanwhile', async () => {
    vi.useFakeTimers();
    const first = held();
    fakeApi({ ...routes(), [listURL]: () => first.reply });
    page();
    await vi.advanceTimersByTimeAsync(livePollMs + 1000);

    first.release(fail(503, 'querylog_unavailable'));
    await settle();

    expect(screen.getByText(/Журнал зараз не читається/)).toBeTruthy();
  });

  it('drops the answer of a filter that was replaced', async () => {
    vi.useFakeTimers();
    const slow = held();
    fakeApi({
      ...routes(),
      [listURL]: () => slow.reply,
      'GET /api/queries?window=24h&status=blocked': ok({ items: ids(7, 7), nextCursor: null }),
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('button', { name: /Заблоковані/ }));
    await settle();
    slow.release(ok({ items: ids(42, 41), nextCursor: null }));
    await settle();

    expect(rows()).toEqual(['d7.example']);
  });

  it('shows every address of the device chosen, and keeps the device in the URL', async () => {
    history.replaceState(null, '', '/journal?device=a1b2c3d4e5f6');
    const calls = fakeApi(routes());
    page();

    await screen.findByText('googleads.g.doubleclick.net');
    expect(calls.find((c) => c.key.startsWith('GET /api/queries?'))?.key).toContain('device=a1b2c3d4e5f6');
    expect(calls.find((c) => c.key.startsWith('GET /api/queries/counts?'))?.key).toContain('device=a1b2c3d4e5f6');
    const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Пристрій' });
    expect(select.value).toBe('a1b2c3d4e5f6');

    fireEvent.change(select, { target: { value: 'ffeeddccbbaa' } });
    await vi.waitFor(() => {
      expect(location.search).toBe('?device=ffeeddccbbaa');
    });
  });

  it('undoes a rule under the filter chosen since', async () => {
    const calls = fakeApi({
      ...routes(),
      'POST /api/rules': ok({ applied: true, devicesMayCacheSec: 7200 }),
      'DELETE /api/rules': ok({ applied: true }),
    });
    page();
    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));
    // toasts of the tests before may still be there: this rule's is the one that names two hours
    const toast = (await screen.findByText(/протягом 2 год/)).closest<HTMLElement>('.toast') ?? document.body;
    const undo = within(toast).getByRole('button', { name: 'Скасувати' });

    fireEvent.click(screen.getByRole('button', { name: /Загрози/ }));
    await vi.waitFor(() => {
      expect(calls.some((c) => c.key.includes('status=threats'))).toBe(true);
    });
    const before = calls.length;
    fireEvent.click(undo);

    await vi.waitFor(() => {
      const reloads = calls.slice(before).filter((c) => c.key.startsWith('GET /api/queries?'));
      expect(reloads.map((c) => c.key)).toEqual(['GET /api/queries?window=24h&status=threats']);
    });
  });

  it('goes live again when the open row is gone after a reload', async () => {
    let gone = false;
    fakeApi({
      ...routes(),
      'GET /api/queries': () => ok({ items: gone ? [allowedEntry] : [blockedEntry, allowedEntry], nextCursor: null }),
      'POST /api/rules': () => {
        gone = true;

        return ok({ applied: true });
      },
    });
    page();
    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    expect(screen.getByText('Чекає, поки рядок відкрито')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));

    await vi.waitFor(() => {
      expect(screen.queryByText('Чекає, поки рядок відкрито')).toBeNull();
    });
  });
});
