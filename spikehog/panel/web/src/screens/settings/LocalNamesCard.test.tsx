import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import type { LocalName, SettingsChange } from '../../api/settings';
import { parseSettings } from '../../api/settings';
import { settingsBody } from '../../test/fixtures';
import { LocalNamesCard } from './LocalNamesCard';

// jsdom has <dialog> but not its modal methods
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    this.removeAttribute('open');
  };
});

afterEach(cleanup);

const nas: LocalName = { name: 'nas', address: '192.168.0.10' };

const card = (names: readonly LocalName[], result = true) => {
  const save = vi.fn<(change: SettingsChange) => Promise<boolean>>(() => Promise.resolve(result));
  render(<LocalNamesCard settings={parseSettings(settingsBody({ localNames: names }))} busy={false} save={save} />);

  return save;
};

const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};

describe('LocalNamesCard', () => {
  it('shows each name with its suffix and address', () => {
    card([nas]);

    expect(screen.getByText('nas.lan')).toBeTruthy();
    expect(screen.getByText('192.168.0.10')).toBeTruthy();
  });

  it('adds a name to the ones there, in lower case', async () => {
    const save = card([nas]);

    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));
    type('Ім’я', ' Printer ');
    type('IP-адреса', '192.168.0.20');
    fireEvent.submit(screen.getByLabelText('Ім’я').closest('form') as HTMLFormElement);

    await vi.waitFor(() => {
      expect(save).toHaveBeenCalledWith({
        localSuffix: 'lan',
        localNames: [nas, { name: 'printer', address: '192.168.0.20' }],
      });
    });
    await vi.waitFor(() => {
      expect(screen.queryByLabelText('IP-адреса')).toBeNull();
    });
  });

  it('refuses a name that is no DNS label, or one already there, without saving', () => {
    const save = card([nas]);
    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));

    for (const bad of ['my_nas', 'media.nas', '-nas', 'NAS']) {
      type('Ім’я', bad);
      type('IP-адреса', '192.168.0.20');
      fireEvent.submit(screen.getByLabelText('Ім’я').closest('form') as HTMLFormElement);
      expect(screen.getByRole('alert')).toBeTruthy();
    }
    expect(save).not.toHaveBeenCalled();
  });

  it('keeps the dialog open when the server refuses the address', async () => {
    const save = card([], false);

    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));
    type('Ім’я', 'nas');
    type('IP-адреса', '8.8.8.8');
    fireEvent.submit(screen.getByLabelText('Ім’я').closest('form') as HTMLFormElement);

    await vi.waitFor(() => {
      expect(save).toHaveBeenCalledOnce();
    });
    expect(screen.getByLabelText('IP-адреса')).toBeTruthy();
  });

  it('removes a name once it is confirmed', async () => {
    const save = card([nas, { name: 'tv', address: '192.168.0.30' }]);

    fireEvent.click(screen.getByRole('button', { name: 'Видалити nas.lan' }));
    fireEvent.click(screen.getByRole('button', { name: 'Видалити' }));

    await vi.waitFor(() => {
      expect(save).toHaveBeenCalledWith({ localNames: [{ name: 'tv', address: '192.168.0.30' }] });
    });
  });

  it('sends a suffix chosen before the first name along with it', async () => {
    const save = card([]);

    fireEvent.click(screen.getByRole('button', { name: '.internal' }));
    expect(save).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '.internal' }).getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(screen.getByRole('button', { name: 'Додати' }));
    type('Ім’я', 'nas');
    type('IP-адреса', '10.0.0.5');
    fireEvent.submit(screen.getByLabelText('Ім’я').closest('form') as HTMLFormElement);

    await vi.waitFor(() => {
      expect(save).toHaveBeenCalledWith({ localSuffix: 'internal', localNames: [{ name: 'nas', address: '10.0.0.5' }] });
    });
  });

  it('moves every name to another suffix', () => {
    const save = card([nas]);

    fireEvent.click(screen.getByRole('button', { name: '.home.arpa' }));

    expect(save).toHaveBeenCalledWith({ localSuffix: 'home.arpa' });
  });
});
