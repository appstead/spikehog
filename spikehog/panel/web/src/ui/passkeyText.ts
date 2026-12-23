import { ApiError, optionalNumber } from '../api/client';
import type { ErrorCode } from '../api/client';
import { t } from '../i18n';
import type { Key } from '../i18n';
import type { PasskeyBlock } from '../lib/webauthn';
import { errorText } from './errors';

/** Why this page cannot use a passkey, and what to do about it. */
export function passkeyBlockText(block: PasskeyBlock): string {
  switch (block) {
    case 'ip_address':
      return t('passkey.ipAddress');
    case 'insecure':
      return t('passkey.insecure');
    case 'unsupported':
      return t('passkey.unsupported');
  }
}

/** The text for a failed passkey step; the attempts left when the panel counted it as a wrong guess. */
export function passkeyErrorText(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return errorText(err);
  }

  const left = optionalNumber(err.body, 'attemptsLeft');
  const attempts = left === null || left === 0 ? '' : t('passkey.attempts', { count: left });
  if (err.code === 'passkey_unavailable') {
    return passkeyBlockText(err.body.reason === 'ip_address' ? 'ip_address' : 'insecure');
  }
  const keys: Partial<Record<ErrorCode, Key>> = {
    passkey_rejected: 'passkey.rejected',
    wrong_password: 'passkey.wrongPassword',
    no_passkey: 'passkey.none',
    passkey_expired: 'passkey.expired',
    bad_passkey: 'passkey.bad',
    too_many_passkeys: 'passkey.tooMany',
    bad_passkey_name: 'passkey.badName',
  };
  const key = keys[err.code];

  return key === undefined ? errorText(err) : t(key, { attempts });
}
