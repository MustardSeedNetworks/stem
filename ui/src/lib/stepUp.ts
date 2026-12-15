/**
 * Password step-up (ADR-0013). An action that changes the host, not just
 * Stem's configuration, needs the administrator's password once more: the
 * daemon trades it for a token bound to this session, good for one request
 * within five minutes. A wrong password is a 403 on the `password` field, so a
 * typo never refreshes or ends the session.
 *
 * Neither request is retried (authFetch leaves a refusal that names a field
 * alone): a retried password check counts as another failure toward the lock,
 * and a retried action would present a token the first attempt already spent.
 */
import { isStepUpGrant } from '@mustardseednetworks/auth-ui/stepup';
import i18n from '../i18n';
import { authFetch } from '../stores/auth-store';
import { clientFailure, throwIfFailed } from './apiError';

/** The header a guarded request carries its step-up token in. */
export const STEP_UP_HEADER = 'X-Stem-Step-Up';

/** Trade the password for the header one guarded request carries. */
export async function stepUpHeaders(password: string): Promise<Record<string, string>> {
  const response = await throwIfFailed(
    await authFetch('/api/v1/auth/step-up', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  );
  const body: unknown = await response.json();
  if (!isStepUpGrant(body)) {
    throw clientFailure(
      'internal',
      i18n.t('errors:stepUp.unreadable'),
      i18n.t('errors:stepUp.unreadableHint'),
    );
  }
  return { [STEP_UP_HEADER]: body.token };
}
