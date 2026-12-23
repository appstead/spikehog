import { t } from '../i18n';
import type { Key } from '../i18n';

// What the setup form checks before sending; the panel enforces the same limits.

/** bcrypt uses only the first 72 bytes of a password (the panel refuses longer ones). */
export const maxPasswordBytes = 72;

export type PasswordProblem = 'too_short' | 'too_long' | 'mismatch';

/** Length in code points, as the panel counts it (utf8.RuneCountInString). */
export function codePoints(s: string): number {
  return Array.from(s).length;
}

/** The panel's length limits alone, for a form without a repeat field. */
export function lengthProblem(password: string, minLength: number): Exclude<PasswordProblem, 'mismatch'> | null {
  if (codePoints(password) < minLength) {
    return 'too_short';
  }
  if (new TextEncoder().encode(password).length > maxPasswordBytes) {
    return 'too_long';
  }

  return null;
}

export function passwordProblem(password: string, repeat: string, minLength: number): PasswordProblem | null {
  const length = lengthProblem(password, minLength);
  if (length !== null) {
    return length;
  }
  if (password !== repeat) {
    return 'mismatch';
  }

  return null;
}

/** 0 (too short) to 4 (very strong): length plus character variety, a hint and not a guarantee. */
export type Strength = 0 | 1 | 2 | 3 | 4;

export function passwordStrength(password: string, minLength: number): Strength {
  const length = codePoints(password);
  if (length < minLength) {
    return 0;
  }

  const classes = [/[a-zа-яґєії]/u, /[A-ZА-ЯҐЄІЇ]/u, /\d/u, /[^\p{L}\d]/u].filter((re) => re.test(password)).length;
  let score = 1;
  if (length >= minLength + 4) {
    score++;
  }
  if (length >= minLength + 10) {
    score++;
  }
  if (classes >= 3) {
    score++;
  }

  return Math.min(score, 4) as Strength;
}

const strengthKeys: Readonly<Record<Strength, Key>> = {
  0: 'password.strength0',
  1: 'password.strength1',
  2: 'password.strength2',
  3: 'password.strength3',
  4: 'password.strength4',
};

export const strengthLabel = (s: Strength): string => t(strengthKeys[s]);
