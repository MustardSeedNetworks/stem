/**
 * Interface approval (D-STEM-95, ADR-0013). Stem sends test traffic only on
 * host interfaces an administrator approved; approving one is confirmed with
 * the password, and the daemon applies it to the next run without a restart.
 */
import { authFetch } from '../stores/auth-store';
import { throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

export const INTERFACE_APPROVAL_ENDPOINT = '/api/v1/interfaces/approvals';

/** Approve one host interface, confirmed with the administrator's password. */
export async function approveInterface(name: string, password: string): Promise<void> {
  const headers = await stepUpHeaders(password);
  await throwIfFailed(
    await authFetch(INTERFACE_APPROVAL_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify({ name }),
      headers,
    }),
  );
}
