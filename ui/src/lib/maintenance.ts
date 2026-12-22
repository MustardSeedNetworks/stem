/**
 * Settings backup, its restore and the support bundle (FR-STEM-4). A settings
 * backup holds no credential, so it needs no password; a restore can make the
 * reflector start at boot, so it does.
 */
import { authFetch } from '../stores/auth-store';
import type { ReadinessResponse } from '../types/generated/readiness';
import type { ReportKey } from '../types/generated/report-key';
import { throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

export const READINESS_ENDPOINT = '/health/ready';
export const REPORT_KEY_ENDPOINT = '/api/v1/report-key';
export const SETTINGS_BACKUP_ENDPOINT = '/api/v1/settings/backup';
export const SETTINGS_RESTORE_ENDPOINT = '/api/v1/settings/restore';
export const SUPPORT_BUNDLE_ENDPOINT = '/api/v1/support-bundle';

/** The daemon's readiness checks. Not ready is a 503 with the same body. */
export async function readReadiness(signal: AbortSignal): Promise<ReadinessResponse> {
  const response = await fetch(READINESS_ENDPOINT, { cache: 'no-store', signal });
  if (response.status !== 503) {
    await throwIfFailed(response);
  }
  return (await response.json()) as ReadinessResponse;
}

/** The public side of the key that signs this Stem's reports. */
export async function readReportKey(signal: AbortSignal): Promise<ReportKey> {
  const response = await throwIfFailed(await authFetch(REPORT_KEY_ENDPOINT, { signal }));
  return (await response.json()) as ReportKey;
}

/** Save a file the daemon answers with, under the name the daemon gave it. */
export async function downloadFile(
  endpoint: string,
  fallbackName: string,
  request?: RequestInit,
): Promise<void> {
  const response = await throwIfFailed(await authFetch(endpoint, request));
  const named = /filename="([^"]+)"/.exec(response.headers.get('Content-Disposition') ?? '');
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement('a');
  link.href = url;
  link.download = named?.[1] ?? fallbackName;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

/** Restore a backup; resolves with what did not carry over, or an empty string. */
export async function restoreSettings(backup: string, password: string): Promise<string> {
  const headers = await stepUpHeaders(password);
  const response = await throwIfFailed(
    await authFetch(SETTINGS_RESTORE_ENDPOINT, { method: 'POST', body: backup, headers }),
  );
  const body = (await response.json()) as { warning?: string };
  return body.warning ?? '';
}
