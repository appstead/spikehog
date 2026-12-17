// What the setup form checks before sending; the panel enforces the same limits.

/** bcrypt uses only the first 72 bytes of a password (the panel refuses longer ones). */
export const maxPasswordBytes = 72;

export type PasswordProblem = 'too_short' | 'too_long' | 'mismatch';

/** Length in code points, as the panel counts it (utf8.RuneCountInString). */
export function codePoints(s: string): number {
  return Array.from(s).length;
}

export function passwordProblem(password: string, repeat: string, minLength: number): PasswordProblem | null {
  if (codePoints(password) < minLength) {
    return 'too_short';
  }
  if (new TextEncoder().encode(password).length > maxPasswordBytes) {
    return 'too_long';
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

export const strengthLabel: Readonly<Record<Strength, string>> = {
  0: 'Закороткий',
  1: 'Слабкий',
  2: 'Середній',
  3: 'Надійний',
  4: 'Дуже надійний',
};
