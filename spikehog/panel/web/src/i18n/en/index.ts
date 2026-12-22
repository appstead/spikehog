import type { Message } from '../types';
import type { Key } from '../uk';
import { devices } from './devices';
import { journal } from './journal';
import { overview } from './overview';
import { shell } from './shell';

export const en: Readonly<Record<Key, Message>> = { ...shell, ...overview, ...journal, ...devices };
