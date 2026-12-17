import { useRef } from 'preact/hooks';

import { copyText, selectText } from '../lib/clipboard';
import { showToast } from './toast';

export type AddressBoxProps = {
  readonly label: string;
  readonly address: string;
  readonly size?: 'large' | 'small';
};

/** An address to type into another device, with a copy button. */
export function AddressBox({ label, address, size = 'large' }: AddressBoxProps) {
  const value = useRef<HTMLElement>(null);

  const copy = async () => {
    if (await copyText(address)) {
      showToast({ tone: 'success', text: 'Адресу скопійовано' });

      return;
    }
    if (value.current !== null) {
      selectText(value.current);
    }
    showToast({ tone: 'info', text: 'Адресу виділено — скопіюйте її: Ctrl+C або ⌘C.' });
  };

  return (
    <div class={`address-box address-box-${size}`}>
      <div class="address-text">
        {size === 'large' && <span class="address-label">{label}</span>}
        <code class="address-value" ref={value} aria-label={size === 'large' ? undefined : label}>
          {address}
        </code>
      </div>
      <button type="button" class="button button-secondary button-small" onClick={() => void copy()}>
        Копіювати
      </button>
    </div>
  );
}
