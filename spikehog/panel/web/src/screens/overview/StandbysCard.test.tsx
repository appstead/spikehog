import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';

import { parseStandbyView } from '../../api/standby';
import { standbyPrimary } from '../../test/fixtures';
import { StandbysCard } from './StandbysCard';

afterEach(cleanup);

const standbys = (over: Record<string, unknown>) => parseStandbyView(standbyPrimary(over)).standbys;

describe('StandbysCard', () => {
  it('shows a standby that keeps up and answers DNS', () => {
    render(<StandbysCard standbys={standbys({})} />);

    expect(screen.getByText('nas · 192.168.0.43')).toBeTruthy();
    expect(screen.getByText(/Синхронізовано щойно · версія 0.5.0/)).toBeTruthy();
    expect(screen.getByText('DNS відповідає')).toBeTruthy();
  });

  it('says when a standby stopped syncing or does not answer DNS', () => {
    render(<StandbysCard standbys={standbys({ lastSync: new Date(Date.now() - 3600_000).toISOString(), dns: false })} />);

    expect(screen.getByText(/давно не звертався/)).toBeTruthy();
    expect(screen.getByText('DNS не відповідає')).toBeTruthy();
  });

  it('asks to update both when their versions differ', () => {
    render(<StandbysCard standbys={standbys({ versionMismatch: true })} />);

    expect(screen.getByText(/Різні версії spikehog — оновіть обидва/)).toBeTruthy();
  });
});
