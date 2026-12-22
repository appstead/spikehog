import { ApiError } from '../api/client';
import type { ErrorCode } from '../api/client';

/** The Ukrainian text for a failure the screen has no special handling for. */
export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return 'Щось пішло не так. Оновіть сторінку.';
  }

  return codeText(err.code);
}

/** The Ukrainian text for an error code, also one the panel reports without failing a request. */
export function codeText(code: ErrorCode): string {
  switch (code) {
    case 'network':
      return 'Немає зв’язку з spikehog. Перевірте, що пристрій увімкнений і в тій самій мережі.';
    case 'blocky_unavailable':
      return 'DNS-сервер spikehog не відповідає. Панель працює, але змінити захист зараз не вийде.';
    case 'unauthorized':
      return 'Сесія завершилась. Увійдіть знову.';
    case 'bad_fixed_ip':
      return 'Ця адреса не з мережі DHCP-сервера, або це адреса роутера чи spikehog.';
    case 'fixed_ip_taken':
      return 'Цю адресу вже закріплено за іншим пристроєм.';
    case 'no_mac':
      return 'spikehog не знає MAC-адреси цього пристрою, тому не може закріпити за ним адресу.';
    case 'dhcp_not_set_up':
      return 'Спершу налаштуйте DHCP-сервер у Налаштуваннях.';
    case 'standby_managed':
      return 'Цей spikehog — резервний: правила, пристрої й налаштування DNS змінюйте на основному.';
    case 'not_standby':
      return 'Цей spikehog уже не резервний.';
    case 'bad_address':
      return 'Вкажіть IP-адресу основного spikehog у вашій мережі або його локальне ім’я, наприклад 192.168.0.42.';
    case 'bad_token':
      return 'Це не токен доступу. Скопіюйте його повністю — він починається з spikehog_.';
    case 'standby_self':
      return 'Це адреса цього ж spikehog. Вкажіть адресу основного.';
    case 'primary_unreachable':
      return 'Основний spikehog не відповідає за цією адресою. Перевірте адресу й порт HTTPS (типово 8443).';
    case 'primary_not_spikehog':
      return 'За цією адресою не spikehog, або на ньому вимкнено HTTPS.';
    case 'primary_changed':
      return 'Сертифікат основного spikehog змінився. Якщо його перевстановили — від’єднайте цей сервер і підключіть знову.';
    case 'primary_bad_token':
      return 'Основний spikehog не знає цього токена. Можливо, його відкликали — створіть новий.';
    case 'primary_wrong_scope':
      return 'Токен має інший доступ. Створіть на основному токен з доступом «Резервний сервер».';
    case 'primary_failed':
      return 'Основний spikehog не зміг віддати налаштування. Спробуйте пізніше.';
    case 'sync_refused':
      return 'Налаштування основного не підходять цьому серверу. Оновіть обидва до однієї версії.';
    case 'sync_version':
      return 'На основному й резервному різні версії spikehog — оновіть обидва.';
    case 'bad_host':
      return 'Панель не відкривається за цією адресою. Відкрийте її за IP-адресою сервера, наприклад http://192.168.0.42:8080.';
    case 'cross_origin':
    case 'json_required':
    case 'bad_request':
    case 'not_found':
    case 'unexpected':
      return 'Панель відповіла неочікувано. Оновіть сторінку — можливо, spikehog щойно оновився.';
    case 'setup_required':
    case 'already_set_up':
    case 'bad_setup_code':
    case 'weak_password':
    case 'wrong_password':
    case 'locked':
    case 'bad_duration':
    case 'stats_disabled':
    case 'querylog_unavailable':
    case 'bad_filter':
    case 'bad_domain':
    case 'too_broad':
    case 'bad_action':
    case 'too_many_rules':
    case 'rule_not_found':
    case 'read_only_rule':
    case 'bad_name':
    case 'bad_kind':
    case 'bad_profile':
    case 'bad_schedule':
    case 'bad_override':
    case 'bad_categories':
    case 'bad_quarantine':
    case 'bad_iot_allow':
    case 'bad_telegram':
    case 'bad_telegram_users':
    case 'bad_ntfy':
    case 'bad_report_time':
    case 'bad_version':
    case 'no_updater':
    case 'update_pending':
    case 'bad_channel':
    case 'not_configured':
    case 'notify_failed':
    case 'device_not_found':
    case 'anomaly_not_found':
    case 'https_required':
    case 'https_off':
    case 'passkey_unavailable':
    case 'no_passkey':
    case 'passkey_rejected':
    case 'passkey_expired':
    case 'bad_passkey':
    case 'bad_passkey_name':
    case 'too_many_passkeys':
    case 'passkey_not_found':
    case 'config_unreadable':
    case 'bad_settings':
    case 'bad_upstream':
    case 'bad_local_name':
    case 'bad_backup':
    case 'bad_devices':
    case 'too_large':
    case 'bad_scope':
    case 'too_many_tokens':
    case 'token_not_found':
    case 'dhcp_unsupported':
    case 'dhcp_not_running':
    case 'dhcp_probe_needed':
    case 'dhcp_probe_failed':
    case 'dhcp_other_server':
    case 'bad_dhcp':
    case 'bad_interface':
    case 'internal':
      return 'Не вдалося виконати дію. Спробуйте ще раз.';
  }
}
