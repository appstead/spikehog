import type { Message } from '../types';
import type { Key } from '../uk';
import { shell } from './shell';

export const en: Readonly<Record<Key, Message>> = { ...shell };
