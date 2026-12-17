import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';

import { Logo, LogoMark } from './Logo';

afterEach(cleanup);

describe('Logo', () => {
  it('lets a screen reader read the name once, not the picture', () => {
    render(<Logo />);

    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByText('spikehog')).toBeTruthy();
  });

  it('draws the mark at the size it is given, from the panel itself', () => {
    const { container } = render(<LogoMark size={56} />);

    const img = container.querySelector('img');
    expect(img?.getAttribute('src')).toBe('/logo-mark.png');
    expect(img?.getAttribute('width')).toBe('56');
    expect(img?.getAttribute('height')).toBe('56');
  });
});
