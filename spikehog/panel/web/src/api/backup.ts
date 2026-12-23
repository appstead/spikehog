import { asRecord, field, isBool, isNumber, isRecord, isString, listField, request, timeField } from './client';

/** GET downloads the backup as a file (the panel names it); the browser sends the session cookie. */
export const backupURL = '/api/backup';

/** The panel refuses a larger backup; checked here too, to say so before sending it. */
export const maxBackupBytes = 4 << 20;

/** A restore rewrites rules, devices and settings, and a big file crosses a slow Wi-Fi: it may take longer. */
const restoreTimeoutMs = 60_000;

/** What a backup file holds, to say so before it is restored; null when it is not a spikehog backup. */
export interface BackupSummary {
  readonly rules: number;
  readonly devices: number;
}

/** Whether v is a backup of a version the panel restores (backup.go: 2 added quarantine and overrides). */
export function isKnownBackup(v: Record<string, unknown>): boolean {
  return v.format === 'spikehog-backup' && (v.version === 1 || v.version === 2);
}

export function summarizeBackup(v: unknown): BackupSummary | null {
  if (!isRecord(v) || !isKnownBackup(v)) {
    return null;
  }

  return {
    rules: Array.isArray(v.rules) ? v.rules.length : 0,
    devices: Array.isArray(v.devices) ? v.devices.length : 0,
  };
}

export interface RestoreResult {
  readonly rules: number;
  readonly devices: number;
  /** The DNS server's settings changed: it restarts with them within seconds. */
  readonly settings: boolean;
}

/** Restores a parsed backup file as it is; the panel checks every part before it writes any. */
export async function restoreBackup(backup: unknown): Promise<RestoreResult> {
  const o = asRecord(await request('POST', backupURL, backup, { timeoutMs: restoreTimeoutMs }));

  return {
    rules: field(o, 'rules', isNumber),
    devices: field(o, 'devices', isNumber),
    settings: field(o, 'settings', isBool),
  };
}

/** A backup the panel wrote by itself at night (nightly_backup.go); it keeps the last 7. */
export interface NightlyBackup {
  readonly name: string;
  readonly created: number;
  /** In bytes. */
  readonly size: number;
}

function parseNightlyBackup(v: unknown): NightlyBackup {
  const o = asRecord(v);

  return { name: field(o, 'name', isString), created: timeField(o, 'created'), size: field(o, 'size', isNumber) };
}

/** The nightly backups, newest first. */
export async function getNightlyBackups(): Promise<NightlyBackup[]> {
  return listField(asRecord(await request('GET', '/api/backup/nightly')), 'backups', parseNightlyBackup);
}

/** GET downloads one nightly backup as a file. */
export function nightlyBackupURL(name: string): string {
  return `/api/backup/nightly/file?name=${encodeURIComponent(name)}`;
}

/** One nightly backup's document, to summarize and then restore like a chosen file. */
export async function getNightlyBackup(name: string): Promise<unknown> {
  return request('GET', nightlyBackupURL(name));
}
