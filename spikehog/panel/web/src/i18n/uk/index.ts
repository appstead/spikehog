import type { Catalog } from '../types';
import { devices } from './devices';
import { journal } from './journal';
import { overview } from './overview';
import { shell } from './shell';

/** The Ukrainian texts, and the source of the keys: every other language has exactly these. */
export const uk = { ...shell, ...overview, ...journal, ...devices } satisfies Catalog;

export type Key = keyof typeof uk;
