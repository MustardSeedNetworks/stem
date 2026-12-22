import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stepUpHeaders } from '../../lib/stepUp';
import { authFetch } from '../../stores/auth-store';
import * as api from './authApi';

vi.mock('../../stores/auth-store', () => ({ authFetch: vi.fn() }));
vi.mock('../../lib/stepUp', () => ({ stepUpHeaders: vi.fn() }));

const signal = new AbortController().signal;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

type Sent = { url: string; init: RequestInit };

/** The one request the last call sent through `fetch` or `authFetch`. */
function sent(transport: { mock: { calls: unknown[][] } }): Sent {
  const [url, init] = transport.mock.calls.at(-1) ?? [];
  return { url: String(url), init: (init ?? {}) as RequestInit };
}

function bodyOf(request: Sent): unknown {
  return JSON.parse(String(request.init.body));
}

function headersOf(request: Sent): Headers {
  return new Headers(request.init.headers);
}

let bare: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  bare = vi.spyOn(globalThis, 'fetch');
  vi.mocked(authFetch).mockReset();
  vi.mocked(stepUpHeaders).mockReset();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('pre-session sign-in calls (bare fetch)', () => {
  it('posts the credentials with cookies and no CSRF header, and signs in on a plain reply', async () => {
    bare.mockResolvedValue(jsonResponse({ ok: true }));

    await expect(api.loginWithPassword('admin', 'pw-1', signal)).resolves.toBeNull();

    const request = sent(bare);
    expect(request.url).toBe('/api/v1/auth/login');
    expect(request.init.method).toBe('POST');
    expect(request.init.credentials).toBe('include');
    expect(bodyOf(request)).toEqual({ username: 'admin', password: 'pw-1' });
    expect(headersOf(request).get('Content-Type')).toBe('application/json');
    expect(headersOf(request).has('X-Csrf-Token')).toBe(false);
    expect(authFetch).not.toHaveBeenCalled();
  });

  it('returns the MFA challenge when a code is due', async () => {
    bare.mockResolvedValue(jsonResponse({ mfaRequired: true, mfaToken: 'mfa-1' }));

    await expect(api.loginWithPassword('admin', 'pw-1', signal)).resolves.toEqual({
      mfaToken: 'mfa-1',
    });
  });

  it('rejects an MFA reply with no token as unreadable', async () => {
    bare.mockResolvedValue(jsonResponse({ mfaRequired: true }));

    await expect(api.loginWithPassword('admin', 'pw-1', signal)).rejects.toMatchObject({
      code: 'internal',
    });
  });

  it('rejects a login reply that is not JSON as unreadable', async () => {
    bare.mockResolvedValue(new Response('<html>', { status: 200 }));

    await expect(api.loginWithPassword('admin', 'pw-1', signal)).rejects.toMatchObject({
      code: 'internal',
    });
  });

  it('maps a refusal to the daemon error, keeping code, field and retryAfter', async () => {
    bare.mockResolvedValue(
      jsonResponse(
        { code: 'rate_limited', message: 'Slow down', field: 'password', retryAfter: 30 },
        429,
      ),
    );

    await expect(api.loginWithPassword('admin', 'bad', signal)).rejects.toMatchObject({
      code: 'rate_limited',
      message: 'Slow down',
      field: 'password',
      retryAfter: 30,
    });
    expect(bare).toHaveBeenCalledTimes(1);
  });

  it('answers a transport failure with an ApiError rather than the raw TypeError', async () => {
    bare.mockRejectedValue(new TypeError('Failed to fetch'));

    const failure: unknown = await api.loginWithPassword('a', 'b', signal).catch((e: unknown) => e);

    expect(failure).not.toBeInstanceOf(TypeError);
    expect(failure).toHaveProperty('code');
    expect(failure).toHaveProperty('message');
  });

  it('reports a request that outlives the deadline as unreachable', async () => {
    vi.spyOn(AbortSignal, 'timeout').mockReturnValue(AbortSignal.abort());
    bare.mockRejectedValue(new DOMException('aborted', 'AbortError'));

    await expect(api.loginWithPassword('a', 'b', signal)).rejects.toMatchObject({
      code: 'unreachable',
    });
  });

  it('posts the MFA token and code to the TOTP endpoint', async () => {
    bare.mockResolvedValue(jsonResponse({}));

    await api.loginWithTotp('mfa-1', '123456', signal);

    const request = sent(bare);
    expect(request.url).toBe('/api/v1/auth/login/totp');
    expect(bodyOf(request)).toEqual({ mfaToken: 'mfa-1', code: '123456' });
  });

  it('surfaces a wrong sign-in code on its field', async () => {
    bare.mockResolvedValue(
      jsonResponse({ code: 'unauthenticated', message: 'Wrong code', field: 'code' }, 401),
    );

    await expect(api.loginWithTotp('mfa-1', '000000', signal)).rejects.toMatchObject({
      field: 'code',
    });
  });
});

describe('passkey sign-in', () => {
  const options = { challenge: 'abc', rpId: 'localhost' };

  it('unwraps go-webauthn publicKey from the begin reply', async () => {
    bare.mockResolvedValue(jsonResponse({ publicKey: options }));

    await expect(api.passkeyLoginBegin(signal)).resolves.toEqual(options);
    const request = sent(bare);
    expect(request.url).toBe('/api/v1/auth/webauthn/login/begin');
    expect(request.init.method).toBe('POST');
    expect(bodyOf(request)).toEqual({});
  });

  it.each([{ publicKey: 'x' }, {}, null, 'text'])(
    'rejects a begin reply %j as unreadable',
    async (reply) => {
      bare.mockResolvedValue(jsonResponse(reply));

      await expect(api.passkeyLoginBegin(signal)).rejects.toMatchObject({ code: 'internal' });
    },
  );

  it('posts the assertion as the finish body', async () => {
    bare.mockResolvedValue(jsonResponse({}));
    const credential = { id: 'cred-1', rawId: 'cred-1', type: 'public-key' };

    await api.passkeyLoginFinish(credential as never, signal);

    const request = sent(bare);
    expect(request.url).toBe('/api/v1/auth/webauthn/login/finish');
    expect(bodyOf(request)).toEqual(credential);
  });
});

describe('recovery', () => {
  it('reads the recovery status with a GET and no body', async () => {
    bare.mockResolvedValue(jsonResponse({ state: 'idle' }));

    await expect(api.recoveryStatus(signal)).resolves.toEqual({ state: 'idle' });
    const request = sent(bare);
    expect(request.url).toBe('/api/v1/recovery/status');
    expect(request.init.method).toBe('GET');
    expect(request.init.body).toBeUndefined();
  });

  it('completes file recovery with the token and the new password', async () => {
    bare.mockResolvedValue(jsonResponse({}));

    await api.recoveryComplete('tok-1', 'new-pw', signal);

    const request = sent(bare);
    expect(request.url).toBe('/api/v1/recovery/complete');
    expect(bodyOf(request)).toEqual({ token: 'tok-1', password: 'new-pw' });
  });

  it('an unusable recovery token is a refusal, not a retry', async () => {
    bare.mockResolvedValue(
      jsonResponse({ code: 'invalid_input', message: 'Bad token', field: 'token' }, 400),
    );

    await expect(api.recoveryComplete('x', 'y', signal)).rejects.toMatchObject({ field: 'token' });
    expect(bare).toHaveBeenCalledTimes(1);
  });

  it('begins passkey recovery and unwraps the options', async () => {
    bare.mockResolvedValue(jsonResponse({ publicKey: { challenge: 'c' } }));

    await expect(api.passkeyRecoveryBegin(signal)).resolves.toEqual({ challenge: 'c' });
    expect(sent(bare).url).toBe('/api/v1/recovery/passkey/begin');
  });

  it('returns the grant a finished passkey recovery issues', async () => {
    const grant = { grant: 'g-1', expiresAt: '2030-01-01T00:00:00Z' };
    bare.mockResolvedValue(jsonResponse(grant));

    await expect(api.passkeyRecoveryFinish({ id: 'c' } as never, signal)).resolves.toEqual(grant);
    const request = sent(bare);
    expect(request.url).toBe('/api/v1/recovery/passkey/finish');
    expect(bodyOf(request)).toEqual({ id: 'c' });
  });

  it('rejects a finish reply that is not a grant', async () => {
    bare.mockResolvedValue(jsonResponse({ grant: '' }));

    await expect(api.passkeyRecoveryFinish({ id: 'c' } as never, signal)).rejects.toMatchObject({
      code: 'internal',
    });
  });

  it('completes passkey recovery with the grant and the new password', async () => {
    bare.mockResolvedValue(jsonResponse({}));

    await api.passkeyRecoveryComplete('g-1', 'new-pw', signal);

    const request = sent(bare);
    expect(request.url).toBe('/api/v1/recovery/passkey/complete');
    expect(bodyOf(request)).toEqual({ grant: 'g-1', password: 'new-pw' });
  });
});

describe('signed-in account calls (authFetch)', () => {
  const guarded = (): Sent => sent(vi.mocked(authFetch) as never);

  beforeEach(() => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({}));
  });

  it('changePassword resolves whether this browser is still signed in', async () => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ signedIn: false }));

    await expect(api.changePassword('old', 'new', true, signal)).resolves.toBe(false);
    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/password');
    expect(bodyOf(request)).toEqual({
      currentPassword: 'old',
      newPassword: 'new',
      revokeApiTokens: true,
    });
    expect(bare).not.toHaveBeenCalled();
  });

  it('changePassword rejects a reply without a boolean signedIn', async () => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ signedIn: 'yes' }));

    await expect(api.changePassword('old', 'new', false, signal)).rejects.toMatchObject({
      code: 'internal',
    });
  });

  it('totpBegin trades the password for a step-up and sends its header', async () => {
    vi.mocked(stepUpHeaders).mockResolvedValue({ 'X-Stem-Step-Up': 'su-1' });
    const enrolment = { secret: 'S', provisioningUri: 'otpauth://x', qrCodePngBase64: 'AAA' };
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ ...enrolment, extra: 1 }));

    await expect(api.totpBegin('pw', signal)).resolves.toEqual(enrolment);

    expect(stepUpHeaders).toHaveBeenCalledWith('pw');
    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/totp/setup');
    expect(headersOf(request).get('X-Stem-Step-Up')).toBe('su-1');
  });

  it('totpBegin rejects an enrolment missing a field', async () => {
    vi.mocked(stepUpHeaders).mockResolvedValue({});
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ secret: 'S' }));

    await expect(api.totpBegin('pw', signal)).rejects.toMatchObject({ code: 'internal' });
  });

  it('a wrong password at step-up ends the action before any guarded request', async () => {
    vi.mocked(stepUpHeaders).mockRejectedValue({
      code: 'permission_denied',
      message: 'Wrong password',
      field: 'password',
    });

    await expect(api.totpBegin('bad', signal)).rejects.toMatchObject({ field: 'password' });
    await expect(api.passkeyRegisterBegin('bad', signal)).rejects.toMatchObject({
      field: 'password',
    });
    await expect(api.passkeyRemove('id', 'bad', signal)).rejects.toMatchObject({
      field: 'password',
    });
    expect(authFetch).not.toHaveBeenCalled();
  });

  it('totpConfirm posts the code', async () => {
    await api.totpConfirm('123456', signal);

    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/totp/verify');
    expect(bodyOf(request)).toEqual({ code: '123456' });
  });

  it('totpRemove posts the password and code', async () => {
    await api.totpRemove('pw', '123456', signal);

    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/totp/disable');
    expect(bodyOf(request)).toEqual({ password: 'pw', code: '123456' });
  });

  it('totpEnabled reads the MFA status with a GET', async () => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ totpEnabled: true }));

    await expect(api.totpEnabled(signal)).resolves.toBe(true);
    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/mfa/status');
    expect(request.init.method).toBe('GET');
  });

  it('totpEnabled rejects a reply without a boolean', async () => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({}));

    await expect(api.totpEnabled(signal)).rejects.toMatchObject({ code: 'internal' });
  });

  it('passkeyRegisterBegin sends the step-up header and unwraps the options', async () => {
    vi.mocked(stepUpHeaders).mockResolvedValue({ 'X-Stem-Step-Up': 'su-2' });
    vi.mocked(authFetch).mockResolvedValue(jsonResponse({ publicKey: { challenge: 'c' } }));

    await expect(api.passkeyRegisterBegin('pw', signal)).resolves.toEqual({ challenge: 'c' });
    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/webauthn/register/begin');
    expect(headersOf(request).get('X-Stem-Step-Up')).toBe('su-2');
  });

  it('passkeyRegisterFinish sends the name with the credential', async () => {
    await api.passkeyRegisterFinish({ id: 'c' } as never, 'Laptop', signal);

    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/webauthn/register/finish');
    expect(bodyOf(request)).toEqual({ name: 'Laptop', credential: { id: 'c' } });
  });

  it('passkeyList returns well-formed entries, with or without lastUsedAt', async () => {
    const list = [
      { id: 'a', name: 'A', createdAt: '2026-01-01T00:00:00Z' },
      { id: 'b', name: 'B', createdAt: '2026-01-02T00:00:00Z', lastUsedAt: '2026-02-01T00:00:00Z' },
    ];
    vi.mocked(authFetch).mockResolvedValue(jsonResponse(list));

    await expect(api.passkeyList(signal)).resolves.toEqual(list);
    expect(guarded().url).toBe('/api/v1/auth/webauthn/credentials');
  });

  it.each([
    [{ not: 'an array' }],
    [[{ id: 'a', name: 'A' }]],
    [[{ id: 'a', name: 'A', createdAt: 'x', lastUsedAt: 5 }]],
  ])('passkeyList rejects %j as unreadable', async (reply) => {
    vi.mocked(authFetch).mockResolvedValue(jsonResponse(reply));

    await expect(api.passkeyList(signal)).rejects.toMatchObject({ code: 'internal' });
  });

  it('passkeyRename escapes the id into the path', async () => {
    await api.passkeyRename('a/b c', 'Phone', signal);

    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/webauthn/credentials/a%2Fb%20c/rename');
    expect(bodyOf(request)).toEqual({ name: 'Phone' });
  });

  it('passkeyRemove DELETEs the credential carrying the step-up header', async () => {
    vi.mocked(stepUpHeaders).mockResolvedValue({ 'X-Stem-Step-Up': 'su-3' });

    await api.passkeyRemove('cred 1', 'pw', signal);

    const request = guarded();
    expect(request.url).toBe('/api/v1/auth/webauthn/credentials/cred%201');
    expect(request.init.method).toBe('DELETE');
    expect(headersOf(request).get('X-Stem-Step-Up')).toBe('su-3');
  });

  it('a refused account call rejects with the daemon error and is not retried', async () => {
    vi.mocked(authFetch).mockResolvedValue(
      jsonResponse({ code: 'permission_denied', message: 'No', field: 'code' }, 403),
    );

    await expect(api.totpConfirm('1', signal)).rejects.toMatchObject({
      code: 'permission_denied',
      field: 'code',
    });
    expect(authFetch).toHaveBeenCalledTimes(1);
  });
});
