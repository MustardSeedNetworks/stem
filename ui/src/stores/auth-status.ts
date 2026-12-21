/**
 * The first-run setup and password recovery statuses the sign-in pages read
 * (GET /api/v1/setup/status and /api/v1/recovery/status), in the shape every
 * product serves. A body that does not match is dropped rather than half
 * rendered: the pages show its host step commands verbatim.
 */
import {
  isRecoveryStatus,
  isSetupStatus,
  type RecoveryStatus,
  type SetupStatus,
} from '@mustardseednetworks/auth-ui/firstrun';
import { type ApiError, failureFromResponse } from '../lib/apiError';

export type { RecoveryStatus, SetupStatus };

export function parseSetupStatus(body: unknown): SetupStatus | null {
  return isSetupStatus(body) ? body : null;
}

export function parseRecoveryStatus(body: unknown): RecoveryStatus | null {
  return isRecoveryStatus(body) ? body : null;
}

/**
 * Reads the setup status. A 503 means setup is pending but the daemon could
 * not write the setup code: its answer names the log and the headless claim,
 * and the page shows that rather than a sign-in form for an account that does
 * not exist yet. Any other failure is null.
 */
export async function fetchSetupStatus(): Promise<
  { status: SetupStatus | null; error: null } | { status: null; error: ApiError } | null
> {
  const response = await fetch('/api/v1/setup/status', { method: 'GET', credentials: 'include' });
  if (response.ok) return { status: parseSetupStatus(await response.json()), error: null };
  if (response.status === 503) return { status: null, error: await failureFromResponse(response) };
  return null;
}
