import { ApiError } from '../api/client';

/** The Ukrainian text for a failure the screen has no special handling for. */
export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return 'Щось пішло не так. Оновіть сторінку.';
  }

  switch (err.code) {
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
