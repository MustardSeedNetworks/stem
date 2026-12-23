/**
 * Stem's sign-in, recovery and account endpoints, for the auth-ui adapters.
 *
 * Every call runs under the caller's signal and the request deadline and
 * rejects with the daemon's ApiError, which the shared screens read (code,
 * field, retryAfter). Pre-session calls (sign-in, recovery) go on bare
 * `fetch`, as the CSRF middleware's exempt list expects; signed-in calls go
 * on `authFetch`, which carries the CSRF header and refreshes a lapsed access
 * token once. A factor change trades the password for a step-up first
 * (lib/stepUp.ts). Nothing here retries a refusal: a retried password or code
 * counts toward the lockout, and a recovery token or step-up token is single
 * use.
 */

import {
  isPasskeyRecoveryGrant,
  type PasskeyRecoveryGrant,
} from '@mustardseednetworks/auth-ui/firstrun';
import {
  clientFailure,
  deadlineFailure,
  failureFromResponse,
  toActionError,
} from '../../lib/apiError';
import { stepUpHeaders } from '../../lib/stepUp';
import { authFetch } from '../../stores/auth-store';
import { deadlineExpired, requestDeadline } from '../../utils/http';

type Transport = (input: string, init: RequestInit) => Promise<Response>;

async function send(
  transport: Transport,
  url: string,
  init: RequestInit,
  signal: AbortSignal,
): Promise<Response> {
  const deadline = requestDeadline();
  try {
    const response = await transport(url, {
      ...init,
      credentials: 'include',
      signal: AbortSignal.any([signal, deadline]),
    });
    if (!response.ok) {
      throw await failureFromResponse(response);
    }
    return response;
  } catch (thrown) {
    throw deadlineExpired(deadline) ? deadlineFailure().error : toActionError(thrown);
  }
}

function post(body: unknown, headers: Record<string, string> = {}): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
  };
}

function unreadable(): never {
  throw toActionError(
    clientFailure(
      'internal',
      'The daemon answered in a form this page cannot read.',
      'Reload the page. If it keeps happening, check that the page and the daemon are the same version.',
    ),
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

async function readJSON(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch {
    return unreadable();
  }
}

// --- Sign-in -----------------------------------------------------------------

export type PasswordLogin = { mfaToken: string } | null;

/** POST auth/login: null when signed in, the MFA challenge when a code is due. */
export async function loginWithPassword(
  username: string,
  password: string,
  signal: AbortSignal,
): Promise<PasswordLogin> {
  const body = await readJSON(
    await send(fetch, '/api/v1/auth/login', post({ username, password }), signal),
  );
  if (isRecord(body) && body.mfaRequired === true) {
    return typeof body.mfaToken === 'string' ? { mfaToken: body.mfaToken } : unreadable();
  }
  return null;
}

/** POST auth/login/totp. */
export async function loginWithTotp(
  mfaToken: string,
  code: string,
  signal: AbortSignal,
): Promise<void> {
  await send(fetch, '/api/v1/auth/login/totp', post({ mfaToken, code }), signal);
}

export async function passkeyLoginBegin(
  signal: AbortSignal,
): Promise<PublicKeyCredentialRequestOptionsJSON> {
  return publicKeyOf<PublicKeyCredentialRequestOptionsJSON>(
    await readJSON(await send(fetch, '/api/v1/auth/webauthn/login/begin', post({}), signal)),
  );
}

export async function passkeyLoginFinish(
  credential: AuthenticationResponseJSON,
  signal: AbortSignal,
): Promise<void> {
  await send(fetch, '/api/v1/auth/webauthn/login/finish', post(credential), signal);
}

/** go-webauthn answers a begin with `{publicKey: options}`. */
function publicKeyOf<T>(body: unknown): T {
  return isRecord(body) && isRecord(body.publicKey) ? (body.publicKey as T) : unreadable();
}

// --- Recovery ----------------------------------------------------------------

export async function recoveryStatus(signal: AbortSignal): Promise<unknown> {
  return readJSON(await send(fetch, '/api/v1/recovery/status', { method: 'GET' }, signal));
}

export async function recoveryComplete(
  token: string,
  password: string,
  signal: AbortSignal,
): Promise<void> {
  await send(fetch, '/api/v1/recovery/complete', post({ token, password }), signal);
}

export async function passkeyRecoveryBegin(
  signal: AbortSignal,
): Promise<PublicKeyCredentialRequestOptionsJSON> {
  return publicKeyOf<PublicKeyCredentialRequestOptionsJSON>(
    await readJSON(await send(fetch, '/api/v1/recovery/passkey/begin', post({}), signal)),
  );
}

export async function passkeyRecoveryFinish(
  credential: AuthenticationResponseJSON,
  signal: AbortSignal,
): Promise<PasskeyRecoveryGrant> {
  const body = await readJSON(
    await send(fetch, '/api/v1/recovery/passkey/finish', post(credential), signal),
  );
  return isPasskeyRecoveryGrant(body) ? body : unreadable();
}

export async function passkeyRecoveryComplete(
  grant: string,
  password: string,
  signal: AbortSignal,
): Promise<void> {
  await send(fetch, '/api/v1/recovery/passkey/complete', post({ grant, password }), signal);
}

// --- Account -----------------------------------------------------------------

/** The step-up header for one guarded request; a wrong password is 403 on field `password`. */
async function stepUpFor(password: string): Promise<Record<string, string>> {
  try {
    return await stepUpHeaders(password);
  } catch (thrown) {
    throw toActionError(thrown);
  }
}

/**
 * POST auth/password. Resolves whether this browser is still signed in: the
 * daemon ends every other session and issues this one a new session, unless
 * it could not.
 */
export async function changePassword(
  currentPassword: string,
  newPassword: string,
  revokeApiTokens: boolean,
  signal: AbortSignal,
): Promise<boolean> {
  const change = post({ currentPassword, newPassword, revokeApiTokens });
  const body = await readJSON(await send(authFetch, '/api/v1/auth/password', change, signal));
  return isRecord(body) && typeof body.signedIn === 'boolean' ? body.signedIn : unreadable();
}

export interface TotpEnrolmentResponse {
  secret: string;
  provisioningUri: string;
  qrCodePngBase64: string;
}

/** POST auth/totp/setup with a step-up for the password. */
export async function totpBegin(
  password: string,
  signal: AbortSignal,
): Promise<TotpEnrolmentResponse> {
  const headers = await stepUpFor(password);
  const body = await readJSON(
    await send(authFetch, '/api/v1/auth/totp/setup', post({}, headers), signal),
  );
  if (
    isRecord(body) &&
    typeof body.secret === 'string' &&
    typeof body.provisioningUri === 'string' &&
    typeof body.qrCodePngBase64 === 'string'
  ) {
    return {
      secret: body.secret,
      provisioningUri: body.provisioningUri,
      qrCodePngBase64: body.qrCodePngBase64,
    };
  }
  return unreadable();
}

export async function totpConfirm(code: string, signal: AbortSignal): Promise<void> {
  await send(authFetch, '/api/v1/auth/totp/verify', post({ code }), signal);
}

export async function totpRemove(
  password: string,
  code: string,
  signal: AbortSignal,
): Promise<void> {
  await send(authFetch, '/api/v1/auth/totp/disable', post({ password, code }), signal);
}

export async function totpEnabled(signal: AbortSignal): Promise<boolean> {
  const body = await readJSON(
    await send(authFetch, '/api/v1/auth/mfa/status', { method: 'GET' }, signal),
  );
  return isRecord(body) && typeof body.totpEnabled === 'boolean' ? body.totpEnabled : unreadable();
}

/** POST webauthn/register/begin with a step-up for the password. */
export async function passkeyRegisterBegin(
  password: string,
  signal: AbortSignal,
): Promise<PublicKeyCredentialCreationOptionsJSON> {
  const headers = await stepUpFor(password);
  return publicKeyOf<PublicKeyCredentialCreationOptionsJSON>(
    await readJSON(
      await send(authFetch, '/api/v1/auth/webauthn/register/begin', post({}, headers), signal),
    ),
  );
}

export async function passkeyRegisterFinish(
  credential: RegistrationResponseJSON,
  name: string,
  signal: AbortSignal,
): Promise<void> {
  await send(
    authFetch,
    '/api/v1/auth/webauthn/register/finish',
    post({ name, credential }),
    signal,
  );
}

export interface PasskeyListEntry {
  id: string;
  name: string;
  createdAt: string;
  lastUsedAt?: string;
}

function isPasskeyListEntry(value: unknown): value is PasskeyListEntry {
  return (
    isRecord(value) &&
    typeof value.id === 'string' &&
    typeof value.name === 'string' &&
    typeof value.createdAt === 'string' &&
    (value.lastUsedAt === undefined || typeof value.lastUsedAt === 'string')
  );
}

export async function passkeyList(signal: AbortSignal): Promise<PasskeyListEntry[]> {
  const body = await readJSON(
    await send(authFetch, '/api/v1/auth/webauthn/credentials', { method: 'GET' }, signal),
  );
  return Array.isArray(body) && body.every(isPasskeyListEntry) ? body : unreadable();
}

const passkeyPath = (id: string): string =>
  `/api/v1/auth/webauthn/credentials/${encodeURIComponent(id)}`;

export async function passkeyRename(id: string, name: string, signal: AbortSignal): Promise<void> {
  await send(authFetch, `${passkeyPath(id)}/rename`, post({ name }), signal);
}

/** DELETE with a step-up for the password. */
export async function passkeyRemove(
  id: string,
  password: string,
  signal: AbortSignal,
): Promise<void> {
  const headers = await stepUpFor(password);
  await send(authFetch, passkeyPath(id), { method: 'DELETE', headers }, signal);
}
