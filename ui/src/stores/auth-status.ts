/**
 * The first-run setup and password recovery statuses the sign-in pages read
 * (GET /api/v1/setup/status and /api/v1/recovery/status). Each host step is
 * kept only when the pages can render it: its command is shown verbatim.
 */
import { type HostStep, isHostStep } from '@mustardseednetworks/auth-ui/hoststep';

/** Server response for GET /api/v1/setup/status. */
export interface SetupStatus {
  needsSetup: boolean;
  username?: string;
  suggestedPassword?: string;
  /** How an administrator on the host reads the setup token; the token itself is never served. */
  setupCodeStep?: HostStep;
}

/** Server response for GET /api/v1/recovery/status. */
export interface RecoveryStatus {
  active: boolean;
  remainingTime?: number;
  /** Creates the trigger file that asks the host for a recovery token. */
  triggerStep?: HostStep;
  /** Prints the outstanding token, while one is. */
  tokenStep?: HostStep;
}

function hostStep(value: unknown): HostStep | undefined {
  return isHostStep(value) ? value : undefined;
}

export function parseSetupStatus(body: unknown): SetupStatus {
  const setup = body as SetupStatus;
  return { ...setup, setupCodeStep: hostStep(setup.setupCodeStep) };
}

export function parseRecoveryStatus(body: unknown): RecoveryStatus {
  const recovery = body as RecoveryStatus;
  return {
    ...recovery,
    triggerStep: hostStep(recovery.triggerStep),
    tokenStep: hostStep(recovery.tokenStep),
  };
}
