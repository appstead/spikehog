import { afterEach, describe, expect, it } from 'vitest';

import { en } from './en';
import { detectLang, setLang, t, tRich } from './index';
import type { Message } from './types';
import { uk } from './uk';

afterEach(() => {
  setLang('uk');
});

const forms = (m: Message): readonly string[] => (typeof m === 'string' ? [m] : Object.values(m));
const placeholders = (s: string): string => [...s.matchAll(/\{(\w+)\}/g)].map((p) => p[1]).sort().join(',');

describe('the catalogs', () => {
  it('have the same keys in both languages', () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(uk).sort());
  });

  it('use the same placeholders in every form of every text', () => {
    for (const [key, ukText] of Object.entries(uk)) {
      const want = placeholders(forms(ukText)[0] ?? '');
      for (const form of [...forms(ukText), ...forms(en[key as keyof typeof uk])]) {
        expect(`${key}: ${placeholders(form)}`).toBe(`${key}: ${want}`);
      }
    }
  });

  it('give each plural the forms its language needs', () => {
    for (const [key, m] of Object.entries(uk)) {
      if (typeof m !== 'string') {
        expect(`${key}: ${Object.keys(m).sort().join(',')}`).toBe(`${key}: few,many,one,other`);
        expect(typeof en[key as keyof typeof uk]).toBe('object');
      }
    }
  });
});

describe('t', () => {
  it('fills in the parameters and picks the plural form by count', () => {
    expect(t('login.attemptsLeft', { count: 1 })).toBe('Ще 1 спроба — потім вхід заблокується на 1 хвилину.');
    expect(t('login.attemptsLeft', { count: 3 })).toBe('Ще 3 спроби — потім вхід заблокується на 1 хвилину.');
    expect(t('login.attemptsLeft', { count: 11 })).toBe('Ще 11 спроб — потім вхід заблокується на 1 хвилину.');
    expect(t('wizard.count', { step: 2 })).toBe('Крок 2 з 3');

    setLang('en');
    expect(t('login.attemptsLeft', { count: 1 })).toBe('1 more attempt, then logging in is locked for 1 minute.');
    expect(t('login.attemptsLeft', { count: 4 })).toBe('4 more attempts, then logging in is locked for 1 minute.');
    expect(document.documentElement.lang).toBe('en');
  });

  it.each([
    [1, 'спроба'],
    [2, 'спроби'],
    [4, 'спроби'],
    [5, 'спроб'],
    [11, 'спроб'],
    [12, 'спроб'],
    [21, 'спроба'],
    [22, 'спроби'],
    [0, 'спроб'],
  ])('picks the Ukrainian form for %i: %s', (n, want) => {
    expect(t('login.attemptsLeft', { count: n })).toBe(`Ще ${String(n)} ${want} — потім вхід заблокується на 1 хвилину.`);
  });

  it('puts elements where the text says', () => {
    expect(tRich('setup.codeHint', { command: 'CMD' })).toEqual(['Його показав інсталятор. Загубили — виконайте на сервері: ', 'CMD', '']);
  });
});

describe('detectLang', () => {
  it('speaks Ukrainian to a browser that lists it, English to any other', () => {
    expect(detectLang(['uk-UA', 'en-US'])).toBe('uk');
    expect(detectLang(['en-US', 'uk'])).toBe('uk');
    expect(detectLang(['en-GB'])).toBe('en');
    expect(detectLang(['de-DE', 'ru'])).toBe('en');
    expect(detectLang(['ukr'])).toBe('en');
    expect(detectLang([])).toBe('en');
  });
});
