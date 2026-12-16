/**
 * Passkey transport over auth-ui's native WebAuthn ceremonies.
 *
 * The daemon returns go-webauthn's `{ publicKey }` envelope with base64url
 * fields, which is the shape `PublicKeyCredential.parse*OptionsFromJSON`
 * reads; auth-ui runs the ceremony and returns the credential's own `toJSON()`.
 * What stays here is stem's half: the endpoints, the request deadline and the
 * mapping of browser refusals onto stem's `ApiFailure`.
 */
import { getPasskeyCredential, supportsPasskeys } from '@mustardseednetworks/auth-ui/webauthn';
import { deadlineExpired, requestDeadline } from '../utils/http';
import { type ApiFailure, clientFailure, deadlineFailure, throwIfFailed } from './apiError';

const API_BASE = '/api/v1/auth/webauthn';

/** The begin endpoints' envelope around the WebAuthn options JSON. */
export interface PasskeyOptions<T> {
  publicKey: T;
}

export interface PasskeyAuthResponse {
  token: string;
  refreshToken?: string;
  expiresAt: number;
}

/**
 * The transport a passkey post runs on — narrow enough that both `fetch` and
 * `authFetch` satisfy it, which `typeof fetch` does not (authFetch takes a
 * `RequestInfo`, not a `URL`).
 */
export type PasskeyTransport = (input: string, init: RequestInit) => Promise<Response>;

function unsupportedFailure(verb: 'use' | 'create'): ApiFailure {
  return clientFailure(
    'precondition',
    `This browser cannot ${verb} a passkey.`,
    'Use a current browser over https, or sign in with your password.',
  );
}

/**
 * Runs one auth-ui ceremony. The browser refuses a prompt the user dismisses
 * with NotAllowedError, and auth-ui raises the same when no credential comes
 * back; both are a cancel, not a bug.
 */
export async function ceremony<T>(verb: 'use' | 'create', run: () => Promise<T>): Promise<T> {
  if (!supportsPasskeys()) {
    throw unsupportedFailure(verb);
  }
  try {
    return await run();
  } catch (error) {
    if (error instanceof DOMException && error.name === 'NotAllowedError') {
      throw clientFailure(
        'aborted',
        'The passkey prompt was dismissed or timed out.',
        'Start again and approve the prompt on your device.',
      );
    }
    throw error;
  }
}

/**
 * Posts to one passkey endpoint through `request`, which is the caller's choice
 * of transport: bare `fetch` for the pre-session sign-in endpoints here, and
 * `authFetch` for the `auth: true` enrolment endpoints in `webauthn-register`
 * — which is also why that flow lives in its own module, so this one need not
 * import the auth store the store itself imports.
 */
export async function postPasskeyJSON<T>(
  path: string,
  body: unknown,
  request: PasskeyTransport,
): Promise<T> {
  const deadline = requestDeadline();
  let response: Response;
  try {
    response = await request(API_BASE + path, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal: deadline,
    });
  } catch (error) {
    if (deadlineExpired(deadline)) {
      throw deadlineFailure();
    }
    throw error;
  }
  await throwIfFailed(response);
  return (await response.json()) as T;
}

export async function loginWithPasskey(): Promise<PasskeyAuthResponse> {
  return ceremony('use', async () => {
    const options = await postPasskeyJSON<PasskeyOptions<PublicKeyCredentialRequestOptionsJSON>>(
      '/login/begin',
      {},
      fetch,
    );
    const credential = await getPasskeyCredential(options.publicKey);
    return postPasskeyJSON<PasskeyAuthResponse>('/login/finish', credential, fetch);
  });
}
