import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import {
  createAccountAdapter,
  createFileRecoveryAdapter,
  createPasskeyRecoveryAdapter,
  createSignInAdapter,
  createTotpQr,
} from './adapters';
import * as api from './authApi';
import type { AuthCopyT } from './authCopy';

vi.mock('./authApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./authApi')>()),
  loginWithPassword: vi.fn(),
  loginWithTotp: vi.fn(),
  recoveryStatus: vi.fn(),
  recoveryComplete: vi.fn(),
  passkeyRecoveryComplete: vi.fn(),
  totpBegin: vi.fn(),
  totpRemove: vi.fn(),
}));
vi.mock('../../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

const t = i18n.t.bind(i18n) as unknown as AuthCopyT;
const signal = new AbortController().signal;

beforeEach(() => {
  useAuthStore.setState({ isAuthenticated: true, loginNotice: null, logoutError: null });
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe('sign-in adapter', () => {
  it('reports signed-in when no code is due', async () => {
    vi.mocked(api.loginWithPassword).mockResolvedValue(null);

    await expect(
      createSignInAdapter(t).password({ username: 'admin', password: 'pw' }, signal),
    ).resolves.toEqual({ status: 'signed-in' });
    expect(api.loginWithPassword).toHaveBeenCalledWith('admin', 'pw', signal);
  });

  it('asks for a code, carrying the MFA token as the challenge', async () => {
    vi.mocked(api.loginWithPassword).mockResolvedValue({ mfaToken: 'mfa-1' });

    await expect(
      createSignInAdapter(t).password({ username: 'admin', password: 'pw' }, signal),
    ).resolves.toEqual({ status: 'totp-required', challenge: 'mfa-1' });
  });

  it('submits the code against the challenge', async () => {
    vi.mocked(api.loginWithTotp).mockResolvedValue(undefined);

    await createSignInAdapter(t).totp({ challenge: 'mfa-1', code: '123456' }, signal);

    expect(api.loginWithTotp).toHaveBeenCalledWith('mfa-1', '123456', signal);
  });

  it('wires the passkey ceremony to the sign-in endpoints', () => {
    const adapter = createSignInAdapter(t);

    expect(adapter.passkey?.begin).toBe(api.passkeyLoginBegin);
    expect(adapter.passkey?.finish).toBe(api.passkeyLoginFinish);
  });
});

describe('file recovery adapter', () => {
  it('returns a readable recovery status as it is', async () => {
    vi.mocked(api.recoveryStatus).mockResolvedValue({ active: false });

    await expect(createFileRecoveryAdapter(t).status(signal)).resolves.toEqual({ active: false });
  });

  it('rejects a status body the screen cannot read', async () => {
    vi.mocked(api.recoveryStatus).mockResolvedValue({ nonsense: true });

    await expect(createFileRecoveryAdapter(t).status(signal)).rejects.toThrow(
      'recovery status unreadable',
    );
  });

  it('completes recovery with the token and the new password', async () => {
    vi.mocked(api.recoveryComplete).mockResolvedValue(undefined);

    await createFileRecoveryAdapter(t).complete({ token: 'tok', password: 'new-pw' }, signal);

    expect(api.recoveryComplete).toHaveBeenCalledWith('tok', 'new-pw', signal);
  });
});

describe('passkey recovery adapter', () => {
  it('completes with the grant and password, and sends sign-in to the callback', async () => {
    vi.mocked(api.passkeyRecoveryComplete).mockResolvedValue(undefined);
    const onSignIn = vi.fn();
    const adapter = createPasskeyRecoveryAdapter(t, onSignIn);

    await adapter.complete({ grant: 'g-1', password: 'new-pw' }, signal);
    adapter.onSignIn();

    expect(api.passkeyRecoveryComplete).toHaveBeenCalledWith('g-1', 'new-pw', signal);
    expect(onSignIn).toHaveBeenCalledOnce();
    expect(adapter.begin).toBe(api.passkeyRecoveryBegin);
    expect(adapter.finish).toBe(api.passkeyRecoveryFinish);
  });
});

describe('TOTP QR', () => {
  const enrolment = { secret: 'S', provisioningUri: 'otpauth://a', qrCodePngBase64: 'QUJD' };

  it('draws nothing before an enrolment', () => {
    expect(createTotpQr().render('otpauth://a')).toBeNull();
  });

  it('draws the PNG the daemon returned for the enrolment URI only', () => {
    const qr = createTotpQr();
    qr.remember(enrolment);

    expect(qr.render('otpauth://other')).toBeNull();
    render(<div>{qr.render('otpauth://a')}</div>);
    expect(screen.getByTestId('totp-qr')).toHaveAttribute('src', 'data:image/png;base64,QUJD');
  });
});

describe('account adapter', () => {
  it('begins TOTP enrolment, remembers the QR, and hands the screen the secret and URI', async () => {
    vi.mocked(api.totpBegin).mockResolvedValue(enrolmentFixture);
    const adapter = createAccountAdapter(t, vi.fn(), vi.fn());

    await expect(adapter.totp.begin('pw', signal)).resolves.toEqual({
      secret: 'S',
      uri: 'otpauth://a',
    });

    render(<div>{adapter.totp.renderQr('otpauth://a')}</div>);
    expect(screen.getByTestId('totp-qr')).toBeInTheDocument();
    expect(api.totpBegin).toHaveBeenCalledWith('pw', signal);
  });

  it('removes TOTP with the password and code', async () => {
    vi.mocked(api.totpRemove).mockResolvedValue(undefined);

    await createAccountAdapter(t, vi.fn(), vi.fn()).totp.remove(
      { password: 'pw', code: '123456' },
      signal,
    );

    expect(api.totpRemove).toHaveBeenCalledWith('pw', '123456', signal);
  });

  it('signs out through the store, and signs the app out when the daemon ended the session', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(
        String(input).includes('csrf-token')
          ? new Response(JSON.stringify({ token: 'c' }), { status: 200 })
          : new Response(null, { status: 204 }),
      ),
    );

    await createAccountAdapter(t, vi.fn(), vi.fn()).signOut();

    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('throws the logout error when the daemon cannot confirm the sign-out', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(
        String(input).includes('csrf-token')
          ? new Response(JSON.stringify({ token: 'c' }), { status: 200 })
          : new Response(null, { status: 500 }),
      ),
    );

    await expect(createAccountAdapter(t, vi.fn(), vi.fn()).signOut()).rejects.toMatchObject({
      code: 'unavailable',
    });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });
});

const enrolmentFixture = {
  secret: 'S',
  provisioningUri: 'otpauth://a',
  qrCodePngBase64: 'QUJD',
};
