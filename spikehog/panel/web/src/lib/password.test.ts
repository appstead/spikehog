import { describe, expect, it } from 'vitest';

import { passwordProblem, passwordStrength } from './password';

describe('passwordProblem', () => {
  it('counts characters, not bytes, for the minimum', () => {
    expect(passwordProblem('пароль1234', 'пароль1234', 10)).toBeNull();
    expect(passwordProblem('short', 'short', 10)).toBe('too_short');
  });

  it('refuses more than bcrypt’s 72 bytes', () => {
    const cyrillic37 = 'я'.repeat(37); // 74 bytes
    expect(passwordProblem(cyrillic37, cyrillic37, 10)).toBe('too_long');
    expect(passwordProblem('a'.repeat(72), 'a'.repeat(72), 10)).toBeNull();
  });

  it('wants the two fields to match', () => {
    expect(passwordProblem('correct horse', 'correct horsE', 10)).toBe('mismatch');
  });
});

describe('passwordStrength', () => {
  it('grows with length and variety', () => {
    expect(passwordStrength('abc', 10)).toBe(0);
    expect(passwordStrength('abcdefghij', 10)).toBe(1);
    expect(passwordStrength('abcdefghijklmn', 10)).toBe(2);
    expect(passwordStrength('Abcdefghijklm1', 10)).toBe(3);
    expect(passwordStrength('Correct-Horse-Battery-1', 10)).toBe(4);
  });
});
