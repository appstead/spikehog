import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fail, notificationsBody, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { NotificationsCard } from './NotificationsCard';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const card = () =>
  render(
    <>
      <NotificationsCard />
      <Toasts />
    </>,
  );

describe('NotificationsCard', () => {
  it('connects Telegram and shows the chat, never the token', async () => {
    const calls = fakeApi({
      'GET /api/notifications': ok(notificationsBody()),
      'PUT /api/notifications': ok(notificationsBody({ telegram: { chatId: '-1001234' } })),
    });
    card();

    fireEvent.input(await screen.findByLabelText('Токен бота'), { target: { value: ' 123456789:AAH-secret ' } });
    fireEvent.input(screen.getByLabelText('Chat id'), { target: { value: '-1001234' } });
    fireEvent.click(screen.getByRole('button', { name: 'Підключити Telegram' }));

    expect(await screen.findByText('Підключено · чат -1001234')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/notifications')?.body).toEqual({
      telegram: { botToken: '123456789:AAH-secret', chatId: '-1001234' },
    });
    expect(screen.queryByLabelText('Токен бота')).toBeNull();
  });

  it('says what is wrong with an ntfy address', async () => {
    fakeApi({
      'GET /api/notifications': ok(notificationsBody()),
      'PUT /api/notifications': fail(422, 'bad_ntfy'),
    });
    card();

    fireEvent.input(await screen.findByLabelText('Адреса теми ntfy'), { target: { value: 'https://192.168.0.5/t' } });
    fireEvent.click(screen.getByRole('button', { name: 'Підключити ntfy' }));

    expect(await screen.findByText(/сервер має бути в інтернеті/)).toBeTruthy();
  });

  it('sends a test and says when the channel refused it', async () => {
    let refuse = false;
    fakeApi({
      'GET /api/notifications': ok(notificationsBody({ ntfy: { server: 'ntfy.sh' } })),
      'POST /api/notifications/test': () => (refuse ? fail(502, 'notify_failed') : ok({ sent: true })),
    });
    card();

    expect(await screen.findByText('Підключено · ntfy.sh')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Тест' }));
    expect(await screen.findByText('Тестове сповіщення надіслано.')).toBeTruthy();

    refuse = true;
    fireEvent.click(screen.getByRole('button', { name: 'Тест' }));
    expect(await screen.findByText('ntfy не прийняв повідомлення. Перевірте налаштування каналу.')).toBeTruthy();
  });

  it('switches an event off, and needs a channel for it', async () => {
    const calls = fakeApi({
      'GET /api/notifications': ok(notificationsBody({ telegram: { chatId: '42' } })),
      'PUT /api/notifications': ok(notificationsBody({ telegram: { chatId: '42' }, events: { newDevice: false, threat: true, dnsDown: true, anomaly: true, report: true } })),
      'DELETE /api/notifications': ok(notificationsBody()),
    });
    card();

    fireEvent.click(await screen.findByRole('switch', { name: 'Новий пристрій у мережі' }));
    expect(await screen.findByText('Збережено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/notifications')?.body).toEqual({
      events: { newDevice: false, threat: true, dnsDown: true, anomaly: true, report: true },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Вимкнути Telegram' }));
    expect(await screen.findByText('Telegram вимкнено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/notifications')?.body).toEqual({ channel: 'telegram' });
    expect(screen.getByRole<HTMLButtonElement>('switch', { name: 'Заблоковано загрозу' }).disabled).toBe(true);
  });
  it('sends the weekly report on the day and hour picked', async () => {
    const calls = fakeApi({
      'GET /api/notifications': ok(notificationsBody({ ntfy: { server: 'ntfy.sh' } })),
      'PUT /api/notifications': ok(notificationsBody({ ntfy: { server: 'ntfy.sh' }, report: { weekday: 0, hour: 9 } })),
    });
    card();

    const day = await screen.findByLabelText<HTMLSelectElement>('День звіту');
    expect(day.value).toBe('1');
    expect(screen.getByLabelText<HTMLSelectElement>('Година звіту').value).toBe('9');

    fireEvent.change(day, { target: { value: '0' } });
    expect(await screen.findByText('Збережено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/notifications')?.body).toEqual({ report: { weekday: 0, hour: 9 } });
  });

  it('hides the report time while the report is off', async () => {
    fakeApi({
      'GET /api/notifications': ok(
        notificationsBody({ ntfy: { server: 'ntfy.sh' }, events: { newDevice: true, threat: true, dnsDown: true, anomaly: true, report: false } }),
      ),
    });
    card();

    expect(await screen.findByRole('switch', { name: 'Тижневий звіт' })).toBeTruthy();
    expect(screen.queryByLabelText('День звіту')).toBeNull();
  });
});
