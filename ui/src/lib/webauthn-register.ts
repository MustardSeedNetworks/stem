/**
 * Passkey enrolment — the authenticated half of the WebAuthn flow.
 *
 * `/api/v1/auth/webauthn/register/{begin,finish}` are registered `auth: true`,
 * so both posts go through `authFetch`: it attaches the CSRF header and, on a
 * 401, refreshes the access token and retries. Enrolment previously ran on
 * `fetchWithCsrf`, which has no 401 branch at all, so an operator whose access
 * token had expired was told the passkey could not be created (#1318).
 *
 * It sits apart from `webauthn.ts` because the auth store imports that module
 * for the pre-session sign-in flow; importing the store back from it would
 * close an import cycle.
 */
import { createPasskeyCredential } from '@mustardseednetworks/auth-ui/webauthn';
import { authFetch } from '../stores/auth-store';
import { ceremony, type PasskeyOptions, postPasskeyJSON } from './webauthn';

interface RegistrationAPI {
  begin: () => Promise<PasskeyOptions<PublicKeyCredentialCreationOptionsJSON>>;
  finish: (credential: RegistrationResponseJSON) => Promise<unknown>;
}

/** The enrolment endpoints, for a caller that runs the ceremony itself (the setup wizard). */
export const registrationAPI: RegistrationAPI = {
  begin: () => postPasskeyJSON('/register/begin', {}, authFetch),
  finish: (credential) => postPasskeyJSON('/register/finish', credential, authFetch),
};

export async function registerPasskey(api: RegistrationAPI = registrationAPI): Promise<void> {
  await ceremony('create', async () => {
    const options = await api.begin();
    await api.finish(await createPasskeyCredential(options.publicKey));
  });
}
