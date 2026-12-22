import type { Catalog } from '../types';
import { cards } from './cards';
import { devices } from './devices';
import { journal } from './journal';
import { overview } from './overview';
import { settings } from './settings';
import { shell } from './shell';
import { welcome } from './welcome';

/** The Ukrainian texts, and the source of the keys: every other language has exactly these. */
export const uk = { ...shell, ...overview, ...journal, ...devices, ...settings, ...cards, ...welcome } satisfies Catalog;

export type Key = keyof typeof uk;
