import { ApiError, optionalNumber } from '../api/client';
import type { ErrorCode } from '../api/client';
import { plural } from '../lib/plural';
import type { PasskeyBlock } from '../lib/webauthn';
import { errorText } from './errors';

/** Why this page cannot use a passkey, and what to do about it. */
export function passkeyBlockText(block: PasskeyBlock): string {
  switch (block) {
    case 'ip_address':
      return 'Passkey прив’язується до назви, а не до IP-адреси. Відкрийте панель за назвою машини (наприклад, nas.local) через HTTPS.';
    case 'insecure':
      return 'Passkey працює лише через HTTPS. Відкрийте панель через HTTPS — див. Налаштування → HTTPS.';
    case 'unsupported':
      return 'Цей браузер не підтримує passkey.';
  }
}

/** The text for a failed passkey step; the attempts left when the panel counted it as a wrong guess. */
export function passkeyErrorText(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return errorText(err);
  }

  const left = optionalNumber(err.body, 'attemptsLeft');
  const attempts = left === null || left === 0 ? '' : ` Ще ${String(left)} ${plural(left, 'спроба', 'спроби', 'спроб')}.`;
  const texts: Partial<Record<ErrorCode, string>> = {
    passkey_rejected: `Passkey не прийнято.${attempts}`,
    wrong_password: `Неправильний пароль.${attempts}`,
    no_passkey: 'Для цієї адреси ще немає passkey. Увійдіть паролем і додайте його в Налаштуваннях.',
    passkey_expired: 'Час на підтвердження минув. Спробуйте ще раз.',
    passkey_unavailable: passkeyBlockText(err.body.reason === 'ip_address' ? 'ip_address' : 'insecure'),
    bad_passkey: 'Пристрій відповів не так, як очікувалося. Спробуйте ще раз або інший пристрій.',
    too_many_passkeys: 'Це максимум passkey. Видаліть той, що вже не потрібен.',
    bad_passkey_name: 'Назва — від 1 до 60 символів.',
  };

  return texts[err.code] ?? errorText(err);
}
