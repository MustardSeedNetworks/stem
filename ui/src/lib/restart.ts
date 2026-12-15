/**
 * Restarting Stem (Settings > Daemon). The daemon answers with its startedAt,
 * shuts down gracefully and starts again in place (foundation pkg/reexec),
 * which ends every session. The app then shows the restart screen until
 * /__version answers with a different startedAt, and asks for sign-in.
 */
import { startedAtFrom } from '@mustardseednetworks/auth-ui/restart';
import i18n from '../i18n';
import { authFetch } from '../stores/auth-store';
import { clientFailure, throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

/** One GET of the public /__version, honouring signal. */
export function probeVersion(signal: AbortSignal): Promise<Response> {
  return fetch('/__version', { cache: 'no-store', signal });
}

/**
 * Ask Stem to restart, confirmed with the administrator's password, and
 * resolve with the startedAt of the daemon that was asked. Read first: if Stem
 * goes away before its 202 reaches this browser, a different startedAt still
 * tells the wait that it restarted.
 */
export async function restartStem(password: string): Promise<string> {
  const since = await startedAtFrom(await probeVersion(AbortSignal.timeout(5000)));
  if (since === null) {
    throw clientFailure(
      'unavailable',
      i18n.t('errors:stepUp.noStartedAt'),
      i18n.t('errors:stepUp.noStartedAtHint'),
    );
  }
  const headers = await stepUpHeaders(password);
  let response: Response;
  try {
    response = await authFetch('/api/v1/service/restart', { method: 'POST', body: '{}', headers });
  } catch (err) {
    // The connection closing under an accepted, confirmed request is what a
    // restart looks like from here; the wait tells the two apart.
    if (err instanceof TypeError) return since;
    throw err;
  }
  await throwIfFailed(response);
  return since;
}
