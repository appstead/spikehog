import { ApiError } from '../api/client';
import type { ErrorCode } from '../api/client';
import { t } from '../i18n';
import type { Key } from '../i18n';

/** The text for a failure the screen has no special handling for. */
export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return t('error.generic');
  }

  return codeText(err.code);
}

/** The text for an error code, also one the panel reports without failing a request. */
export function codeText(code: ErrorCode): string {
  return t(codeKey(code));
}

function codeKey(code: ErrorCode): Key {
  switch (code) {
    case 'network':
      return 'error.network';
    case 'blocky_unavailable':
      return 'error.blockyUnavailable';
    case 'unauthorized':
      return 'error.unauthorized';
    case 'bad_fixed_ip':
      return 'error.badFixedIp';
    case 'fixed_ip_taken':
      return 'error.fixedIpTaken';
    case 'no_mac':
      return 'error.noMac';
    case 'dhcp_not_set_up':
      return 'error.dhcpNotSetUp';
    case 'standby_managed':
      return 'error.standbyManaged';
    case 'not_standby':
      return 'error.notStandby';
    case 'bad_address':
      return 'error.badAddress';
    case 'bad_token':
      return 'error.badToken';
    case 'standby_self':
      return 'error.standbySelf';
    case 'primary_unreachable':
      return 'error.primaryUnreachable';
    case 'primary_not_spikehog':
      return 'error.primaryNotSpikehog';
    case 'primary_changed':
      return 'error.primaryChanged';
    case 'primary_bad_token':
      return 'error.primaryBadToken';
    case 'primary_wrong_scope':
      return 'error.primaryWrongScope';
    case 'primary_failed':
      return 'error.primaryFailed';
    case 'sync_refused':
      return 'error.syncRefused';
    case 'sync_version':
      return 'error.syncVersion';
    case 'bad_host':
      return 'error.badHost';
    case 'cross_origin':
    case 'json_required':
    case 'bad_request':
    case 'not_found':
    case 'unexpected':
      return 'error.unexpected';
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
    case 'bad_pause':
    case 'bad_categories':
    case 'bad_quarantine':
    case 'bad_iot_allow':
    case 'bad_telegram':
    case 'bad_telegram_users':
    case 'bad_language':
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
    case 'no_backup':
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
      return 'error.failed';
  }
}
