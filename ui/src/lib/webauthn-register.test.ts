import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useAuthStore } from '../stores/auth-store';
import { registerPasskey } from './webauthn-register';

const authUI = vi.hoisted(() => ({
  supportsPasskeys: vi.fn(() => true),
  createPasskeyCredential: vi.fn(),
}));
vi.mock('@mustardseednetworks/auth-ui/webauthn', () => authUI);

const creationOptions = {
  rp: { name: 'Stem' },
  user: { id: 'AQ', name: 'admin', displayName: 'Administrator' },
  challenge: 'AQID',
  pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
};

const attestation = {
  id: 'credential',
  rawId: 'AQ',
  type: 'public-key',
  clientExtensionResults: {},
  response: { clientDataJSON: 'Ag', attestationObject: 'Aw', transports: [] },
};

beforeEach(() => {
  authUI.supportsPasskeys.mockReturnValue(true);
  authUI.createPasskeyCredential.mockResolvedValue(attestation);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('passkey registration', () => {
  it('runs the ceremony on the unwrapped options and posts its credential JSON', async () => {
    const begin = vi.fn().mockResolvedValue({ publicKey: creationOptions });
    const finish = vi.fn().mockResolvedValue({ success: true, credentialId: 'credential' });

    await registerPasskey({ begin, finish });

    expect(authUI.createPasskeyCredential).toHaveBeenCalledWith(creationOptions);
    expect(finish).toHaveBeenCalledWith(attestation);
  });

  it('maps a dismissed prompt to a cancel and never posts finish', async () => {
    authUI.createPasskeyCredential.mockRejectedValue(new DOMException('no', 'NotAllowedError'));
    const finish = vi.fn();

    await expect(
      registerPasskey({ begin: vi.fn().mockResolvedValue({ publicKey: creationOptions }), finish }),
    ).rejects.toMatchObject({ error: { code: 'aborted' } });
    expect(finish).not.toHaveBeenCalled();
  });

  it('fails before contacting the daemon when WebAuthn is unavailable', async () => {
    authUI.supportsPasskeys.mockReturnValue(false);
    const begin = vi.fn();

    await expect(registerPasskey({ begin, finish: vi.fn() })).rejects.toThrow(
      'This browser cannot create a passkey.',
    );
    expect(begin).not.toHaveBeenCalled();
  });
});

describe('passkey registration over the wire', () => {
  it('refreshes and retries when the access token has expired', async () => {
    // The same defect as the role switch (#1318): enrolling a passkey posts to
    // /auth/webauthn/register/{begin,finish}, both registered `auth: true`, and
    // fetchWithCsrf has no 401 branch — so an expired access token surfaced to
    // the operator as a failed enrolment instead of refreshing and succeeding.
    useAuthStore.setState({ isAuthenticated: true });
    let accessTokenValid = false;
    const csrfTokens = new Map<string, string | null>();
    const fetchMock = vi.fn(async (input: RequestInfo, init: RequestInit = {}) => {
      const url = String(input);
      if (url.includes('/auth/csrf-token')) {
        return new Response(JSON.stringify({ token: 'csrf' }), { status: 200 });
      }
      if (url.includes('/auth/refresh')) {
        accessTokenValid = true;
        return new Response(null, { status: 200 });
      }
      csrfTokens.set(url, new Headers(init.headers ?? {}).get('X-Csrf-Token'));
      if (!accessTokenValid) {
        return new Response(null, { status: 401 });
      }
      if (url.endsWith('/register/begin')) {
        return new Response(JSON.stringify({ publicKey: creationOptions }), { status: 200 });
      }
      return new Response(JSON.stringify({ success: true }), { status: 200 });
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(registerPasskey()).resolves.toBeUndefined();

    const urls = fetchMock.mock.calls.map(([input]) => String(input));
    expect(urls).toContain('/api/v1/auth/refresh');
    expect(urls.filter((url) => url.endsWith('/register/finish'))).toHaveLength(1);
    // Both posts, not just the one the 401 lands on: a call left on bare fetch
    // carries no CSRF header and the daemon answers it 403.
    expect([...csrfTokens]).toEqual([
      ['/api/v1/auth/webauthn/register/begin', 'csrf'],
      ['/api/v1/auth/webauthn/register/finish', 'csrf'],
    ]);
  });
});
