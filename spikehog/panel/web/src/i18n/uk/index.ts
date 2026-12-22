import type { Catalog } from '../types';
import { overview } from './overview';
import { shell } from './shell';

/** The Ukrainian texts, and the source of the keys: every other language has exactly these. */
export const uk = { ...shell, ...overview } satisfies Catalog;

export type Key = keyof typeof uk;
