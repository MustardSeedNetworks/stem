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

export type { RecoveryStatus, SetupStatus };

export function parseSetupStatus(body: unknown): SetupStatus | null {
  return isSetupStatus(body) ? body : null;
}

export function parseRecoveryStatus(body: unknown): RecoveryStatus | null {
  return isRecoveryStatus(body) ? body : null;
}
