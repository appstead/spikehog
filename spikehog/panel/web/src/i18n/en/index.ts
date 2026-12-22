import type { Message } from '../types';
import type { Key } from '../uk';
import { cards } from './cards';
import { devices } from './devices';
import { journal } from './journal';
import { overview } from './overview';
import { settings } from './settings';
import { shell } from './shell';
import { welcome } from './welcome';

export const en: Readonly<Record<Key, Message>> = { ...shell, ...overview, ...journal, ...devices, ...settings, ...cards, ...welcome };
