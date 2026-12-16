import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ceremony, loginWithPasskey } from './webauthn';

const authUI = vi.hoisted(() => ({
  supportsPasskeys: vi.fn(() => true),
  getPasskeyCredential: vi.fn(),
}));
vi.mock('@mustardseednetworks/auth-ui/webauthn', () => authUI);

const assertion = {
  id: 'credential',
  rawId: 'AQ',
  type: 'public-key',
  clientExtensionResults: {},
  response: { clientDataJSON: 'Ag', authenticatorData: 'Aw', signature: 'BA' },
};

beforeEach(() => {
  authUI.supportsPasskeys.mockReturnValue(true);
  authUI.getPasskeyCredential.mockResolvedValue(assertion);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe('passkey sign-in', () => {
  it('unwraps the options envelope and posts the credential JSON', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ publicKey: { challenge: 'AQID' } }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ token: 'token', expiresAt: 1 }), { status: 200 }),
      );
    vi.stubGlobal('fetch', fetchMock);

    await expect(loginWithPasskey()).resolves.toEqual({ token: 'token', expiresAt: 1 });

    expect(authUI.getPasskeyCredential).toHaveBeenCalledWith({ challenge: 'AQID' });
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      '/api/v1/auth/webauthn/login/begin',
      '/api/v1/auth/webauthn/login/finish',
    ]);
    expect(fetchMock.mock.calls[0]?.[1]?.signal).toBeInstanceOf(AbortSignal);
    expect(JSON.parse(String(fetchMock.mock.calls[1]?.[1]?.body))).toEqual(assertion);
  });

  it('fails before contacting the daemon when the browser has no passkey support', async () => {
    authUI.supportsPasskeys.mockReturnValue(false);
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    await expect(loginWithPasskey()).rejects.toMatchObject({
      error: { code: 'precondition', message: 'This browser cannot use a passkey.' },
    });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('surfaces a daemon refusal without running the ceremony', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: { code: 'unauthorized', message: 'no' } }), {
          status: 401,
        }),
      ),
    );

    await expect(loginWithPasskey()).rejects.toBeDefined();
    expect(authUI.getPasskeyCredential).not.toHaveBeenCalled();
  });
});

describe('passkey ceremony', () => {
  it('turns a dismissed prompt (NotAllowedError) into a cancel, and passes other errors through', async () => {
    await expect(
      ceremony('use', () => Promise.reject(new DOMException('no', 'NotAllowedError'))),
    ).rejects.toMatchObject({ error: { code: 'aborted' } });
    const other = new Error('boom');
    await expect(ceremony('use', () => Promise.reject(other))).rejects.toBe(other);
    await expect(ceremony('use', () => Promise.resolve(7))).resolves.toBe(7);
  });

  it('names an unsupported browser with a next step', async () => {
    authUI.supportsPasskeys.mockReturnValue(false);
    const run = vi.fn();

    const failure = await ceremony('create', run).catch((error: unknown) => error);

    expect(failure).toMatchObject({
      error: { code: 'precondition', message: 'This browser cannot create a passkey.' },
    });
    expect((failure as { error: { hint?: string } }).error.hint).toBeTruthy();
    expect(run).not.toHaveBeenCalled();
  });
});
