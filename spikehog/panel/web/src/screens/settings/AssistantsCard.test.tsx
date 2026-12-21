import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fail, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { AssistantsCard } from './AssistantsCard';

// jsdom has <dialog> but not its modal methods
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    this.removeAttribute('open');
  };
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const page = () =>
  render(
    <>
      <AssistantsCard />
      <Toasts />
    </>,
  );

const minute = 60_000;
const iso = (msAgo: number) => new Date(Date.now() - msAgo).toISOString();

const laptop = { id: 't1', name: 'Claude Code · ноутбук', scope: 'read', createdAt: iso(3 * 86_400_000), lastUsedAt: iso(5 * minute) };
const desktop = { id: 't2', name: 'Claude Desktop', scope: 'manage', createdAt: iso(86_400_000) };

const secret = 'spikehog_Qm7xK2vR9pL4tZ8nB3wY6cH1dF5gJ0sA';

/** Opens the create dialog once the tokens are loaded: the button waits for them. */
async function openCreate(): Promise<HTMLElement> {
  await screen.findByText(/адреса \/mcp не відповідає/);
  fireEvent.click(screen.getByRole('button', { name: 'Новий токен' }));

  return screen.findByRole('dialog', { name: 'Новий токен для асистента' });
}

describe('AssistantsCard', () => {
  it('lists the tokens with their access and the address assistants connect to', async () => {
    fakeApi({ 'GET /api/tokens': ok({ tokens: [laptop, desktop] }) });
    page();

    const list = await screen.findByRole('list', { name: 'Токени' });
    const rows = within(list).getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    expect(within(rows[0] as HTMLElement).getByText('Читання')).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText('Використано 5 хв тому')).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText('Керування')).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText('Ще не використовувався')).toBeTruthy();
    expect(screen.getByText(`${window.location.origin}/mcp`)).toBeTruthy();
  });

  it('says the endpoint is off while there is no token', async () => {
    fakeApi({ 'GET /api/tokens': ok({ tokens: [] }) });
    page();

    expect(await screen.findByText(/адреса \/mcp не відповідає/)).toBeTruthy();
    expect(screen.queryByText(`${window.location.origin}/mcp`)).toBeNull();
  });

  it('creates a read-only token by default and shows its secret once, with the Claude Code command', async () => {
    const calls = fakeApi({
      'GET /api/tokens': ok({ tokens: [] }),
      'POST /api/tokens': { status: 201, body: { token: { ...laptop, lastUsedAt: undefined }, secret } },
    });
    page();

    const form = await openCreate();
    fireEvent.input(within(form).getByLabelText('Назва'), { target: { value: '  Claude Code · ноутбук ' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Створити токен' }));

    const shown = await screen.findByRole('dialog', { name: 'Токен «Claude Code · ноутбук» створено' });
    expect(calls.find((c) => c.key === 'POST /api/tokens')?.body).toEqual({ name: 'Claude Code · ноутбук', scope: 'read' });
    expect(within(shown).getByLabelText('Токен').textContent).toBe(secret);
    expect(within(shown).getByLabelText('Підключити Claude Code').textContent).toBe(
      `claude mcp add --transport http spikehog ${window.location.origin}/mcp --header "Authorization: Bearer ${secret}"`,
    );

    fireEvent.click(within(shown).getByRole('button', { name: 'Готово' }));

    // the secret is not kept anywhere on the page once the dialog closes
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.body.textContent).not.toContain(secret);
  });

  it('creates a token with manage access when that is chosen', async () => {
    const calls = fakeApi({
      'GET /api/tokens': ok({ tokens: [] }),
      'POST /api/tokens': { status: 201, body: { token: desktop, secret } },
    });
    page();

    const form = await openCreate();
    fireEvent.input(within(form).getByLabelText('Назва'), { target: { value: 'Claude Desktop' } });
    fireEvent.click(within(form).getByRole('radio', { name: /Керування/ }));
    fireEvent.click(within(form).getByRole('button', { name: 'Створити токен' }));

    await screen.findByRole('dialog', { name: 'Токен «Claude Desktop» створено' });
    expect(calls.find((c) => c.key === 'POST /api/tokens')?.body).toEqual({ name: 'Claude Desktop', scope: 'manage' });
  });

  it('creates a token for a standby spikehog with no assistant command', async () => {
    const standby = { ...desktop, name: 'NAS', scope: 'sync' };
    const calls = fakeApi({
      'GET /api/tokens': ok({ tokens: [] }),
      'POST /api/tokens': { status: 201, body: { token: standby, secret } },
    });
    page();

    const form = await openCreate();
    fireEvent.input(within(form).getByLabelText('Назва'), { target: { value: 'NAS' } });
    fireEvent.click(within(form).getByRole('radio', { name: /Резервний сервер/ }));
    fireEvent.click(within(form).getByRole('button', { name: 'Створити токен' }));

    const done = await screen.findByRole('dialog', { name: 'Токен «NAS» створено' });
    expect(calls.find((c) => c.key === 'POST /api/tokens')?.body).toEqual({ name: 'NAS', scope: 'sync' });
    expect(within(done).getByText(/Налаштування → Резервний сервер/)).toBeTruthy();
    expect(within(done).queryByText('Підключити Claude Code')).toBeNull();
  });

  it('asks for a name before sending anything', async () => {
    const calls = fakeApi({ 'GET /api/tokens': ok({ tokens: [] }) });
    page();

    const form = await openCreate();
    fireEvent.click(within(form).getByRole('button', { name: 'Створити токен' }));

    expect(await within(form).findByText(/Дайте токену назву/)).toBeTruthy();
    expect(calls.some((c) => c.key === 'POST /api/tokens')).toBe(false);
  });

  it('says why the panel refused a token', async () => {
    fakeApi({ 'GET /api/tokens': ok({ tokens: [] }), 'POST /api/tokens': fail(422, 'too_many_tokens') });
    page();

    const form = await openCreate();
    fireEvent.input(within(form).getByLabelText('Назва'), { target: { value: 'Ще один' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Створити токен' }));

    expect(await within(form).findByText(/Можна мати до 10 токенів/)).toBeTruthy();
  });

  it('revokes a token only once it is confirmed', async () => {
    const calls = fakeApi({
      'GET /api/tokens': ok({ tokens: [laptop, desktop] }),
      'DELETE /api/tokens': ok({ tokens: [laptop] }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Відкликати «Claude Desktop»' }));
    const dialog = await screen.findByRole('dialog', { name: 'Відкликати «Claude Desktop»?' });
    expect(calls.some((c) => c.key === 'DELETE /api/tokens')).toBe(false);

    fireEvent.click(within(dialog).getByRole('button', { name: 'Відкликати' }));

    expect(await screen.findByText('Токен «Claude Desktop» відкликано')).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/tokens')?.body).toEqual({ id: 't2' });
    expect(screen.getAllByRole('listitem')).toHaveLength(1);
  });

  it('offers no new token once there are ten', async () => {
    const ten = Array.from({ length: 10 }, (_, i) => ({ ...laptop, id: `t${String(i)}`, name: `Токен ${String(i)}` }));
    fakeApi({ 'GET /api/tokens': ok({ tokens: ten }) });
    page();

    await screen.findByRole('list', { name: 'Токени' });
    expect(screen.getByRole('button', { name: 'Новий токен' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText(/Це максимум — 10 токенів/)).toBeTruthy();
  });
});
