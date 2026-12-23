import type { ComponentChildren } from 'preact';

import { en } from './en';
import type { Message } from './types';
import { uk } from './uk';
import type { Key } from './uk';

export type { Key } from './uk';

export const langs = ['uk', 'en'] as const;
export type Lang = (typeof langs)[number];

export const isLang = (v: unknown): v is Lang => langs.some((l) => l === v);

const catalogs: Readonly<Record<Lang, Readonly<Record<Key, Message>>>> = { uk, en };
/** The locale dates and numbers are written in; en-GB keeps a 24-hour clock and day-month order. */
const locales: Readonly<Record<Lang, string>> = { uk: 'uk-UA', en: 'en-GB' };

let current: Lang = 'uk';
let rules = new Intl.PluralRules(current);

export const lang = (): Lang => current;
export const locale = (): string => locales[current];

/** Switches the language t() speaks. Text already rendered stays: the app reloads after a change. */
export function setLang(l: Lang): void {
  current = l;
  rules = new Intl.PluralRules(l);
  document.documentElement.lang = l;
}

/** Ukrainian for a browser that lists it among its languages, English for any other. */
export function detectLang(languages: readonly string[]): Lang {
  return languages.some((l) => l.toLowerCase() === 'uk' || l.toLowerCase().startsWith('uk-')) ? 'uk' : 'en';
}

const storageKey = 'spikehog.lang';

/** The language this browser last used, so the login page speaks it too before any preference is read. */
export function storedLang(): Lang | null {
  try {
    const v = localStorage.getItem(storageKey);

    return isLang(v) ? v : null;
  } catch {
    return null;
  }
}

/** Remembers l in this browser; false when it cannot (private mode). */
export function storeLang(l: Lang): boolean {
  try {
    localStorage.setItem(storageKey, l);

    return true;
  } catch {
    return false;
  }
}

export function startLang(): void {
  setLang(storedLang() ?? detectLang(navigator.languages));
}

export type Params = Readonly<Record<string, string | number>>;

function pick(key: Key, params: Params | undefined): string {
  const m = catalogs[current][key];
  if (typeof m === 'string') {
    return m;
  }

  const count = params?.count;

  return (typeof count === 'number' ? m[rules.select(count)] : undefined) ?? m.other;
}

const placeholder = /\{(\w+)\}/g;

/** The text of key in the current language, with {name} replaced by params.name; a plural picks by params.count. */
export function t(key: Key, params?: Params): string {
  return pick(key, params).replace(placeholder, (whole, name: string) => {
    const v = params?.[name];

    return v === undefined ? whole : String(v);
  });
}

/** t for text with elements in it: {name} takes parts.name (a link, bold text) or params.name. */
export function tRich(key: Key, parts: Readonly<Record<string, ComponentChildren>>, params?: Params): ComponentChildren[] {
  return pick(key, params)
    .split(placeholder)
    .map((piece, i) => {
      if (i % 2 === 0) {
        return piece;
      }

      const v = params?.[piece];

      return piece in parts ? parts[piece] : v === undefined ? `{${piece}}` : String(v);
    });
}
