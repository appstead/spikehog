import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { ok, reportBody } from '../../test/fixtures';
import { WeekCard } from './WeekCard';

afterEach(cleanup);

describe('WeekCard', () => {
  it('shows the week the weekly report sends', async () => {
    fakeApi({ 'GET /api/report': ok(reportBody()) });
    render(<WeekCard node="" />);

    expect(await screen.findByText('214 530')).toBeTruthy();
    expect(screen.getByText(/14 груд\. – 21 груд\./)).toBeTruthy();
    expect(screen.getByText('Загрози зупинено на: Планшет (3).')).toBeTruthy();
    expect(screen.getByText('Новий пристрій: 192.168.0.150.')).toBeTruthy();
    expect(screen.getByText(/googleads\.g\.doubleclick\.net \(4 210\)/)).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says when the journal keeps less than the week', async () => {
    fakeApi({ 'GET /api/report': ok(reportBody({ partial: true, from: '2026-12-20T09:00:00Z' })) });
    render(<WeekCard node="" />);

    expect(await screen.findByText(/дані лише з 20 груд\./)).toBeTruthy();
  });

  it('says when the journal is still empty', async () => {
    fakeApi({
      'GET /api/report': ok(
        reportBody({ partial: true, from: '2026-12-21T09:00:00Z', queries: 0, blocked: 0, threats: 0, topBlocked: [], threatDevices: [], newDevices: [], newDeviceCount: 0 }),
      ),
    });
    render(<WeekCard node="" />);

    expect(await screen.findByText('Журнал поки порожній.')).toBeTruthy();
    expect(screen.queryByText(/Найчастіше блокувалися/)).toBeNull();
  });
});
