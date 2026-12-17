import { describe, expect, it } from 'vitest';

import css from './tokens.css?raw';

type Theme = 'light' | 'dark';

/** The colour tokens of a theme: :root, then the dark block's overrides. */
function tokens(theme: Theme): Map<string, string> {
  const blocks = theme === 'light' ? [css.slice(0, css.indexOf('@media'))] : [css.slice(0, css.indexOf('@media')), css.slice(css.indexOf(":root[data-theme='dark']"))];
  const out = new Map<string, string>();
  for (const block of blocks) {
    for (const m of block.matchAll(/(--color-[\w-]+):\s*(#[0-9a-fA-F]{6})\b/g)) {
      const [, name, value] = m;
      if (name !== undefined && value !== undefined) {
        out.set(name, value);
      }
    }
  }

  return out;
}

/** WCAG 2.x relative luminance and contrast ratio. */
function luminance(hex: string): number {
  const channel = (i: number) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;

    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };

  return 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5);
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number];

  return (hi + 0.05) / (lo + 0.05);
}

const white = '#FFFFFF';

/** Text and the backgrounds it sits on in the UI; every pair must reach WCAG AA for body text (4.5:1). */
const pairs: readonly (readonly [string, string])[] = [
  ['--color-text-primary', '--color-neutral-surface'],
  ['--color-text-primary', '--color-neutral-background'],
  ['--color-text-secondary', '--color-neutral-surface'],
  ['--color-text-secondary', '--color-neutral-background'],
  ['--color-text-muted', '--color-neutral-surface'],
  ['--color-text-muted', '--color-neutral-background'],
  ['--color-brand-text', '--color-neutral-surface'],
  ['--color-brand-text', '--color-brand-soft'],
  ['--color-status-allowed-text', '--color-status-allowed-soft'],
  ['--color-status-blocked-text', '--color-status-blocked-soft'],
  ['--color-status-warning-text', '--color-status-warning-soft'],
  ['--color-status-cached-text', '--color-status-cached-soft'],
  ['--color-status-blocked-text', '--color-neutral-surface'],
  // white text on filled buttons
  ['#FFFFFF', '--color-brand-primary'],
  ['#FFFFFF', '--color-danger-fill'],
];

describe('colour tokens', () => {
  for (const theme of ['light', 'dark'] as const) {
    it(`reach WCAG AA contrast for text in the ${theme} theme`, () => {
      const t = tokens(theme);
      const value = (name: string) => (name.startsWith('#') ? name : t.get(name)) ?? white;
      const failing = pairs
        .map(([fg, bg]) => ({ pair: `${fg} on ${bg}`, ratio: Math.round(contrast(value(fg), value(bg)) * 100) / 100 }))
        .filter((p) => p.ratio < 4.5);

      expect(failing).toEqual([]);
    });
  }
});
