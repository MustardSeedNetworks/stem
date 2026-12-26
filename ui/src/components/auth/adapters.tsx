/**
 * Stem's adapters for the shared auth-ui screens: the gate's probe, sign-in,
 * file and passkey recovery, and account security. The screens own the flows
 * and their states; these supply Stem's endpoints (authApi.ts), its copy
 * (authCopy.ts) and the test IDs the E2E specs find them by.
 */

import type { AccountAdapter, AccountTestIds } from '@mustardseednetworks/auth-ui/account';
import { isRecoveryStatus, type RecoveryStatus } from '@mustardseednetworks/auth-ui/firstrun';
import type {
  PasskeyRecoveryAdapter,
  PasskeyRecoveryTestIds,
} from '@mustardseednetworks/auth-ui/recovery';
import type {
  AuthGateAdapter,
  FileRecoveryAdapter,
  FileRecoveryTestIds,
  GateState,
  SignInAdapter,
  SignInTestIds,
} from '@mustardseednetworks/auth-ui/signin';
import type { ReactNode } from 'react';
import { fetchTokens, isExpired } from '../../lib/apiTokens';
import { invalidateCsrfToken } from '../../lib/csrf';
import { fetchSetupStatus } from '../../stores/auth-status';
import { probeSession, useAuthStore } from '../../stores/auth-store';
import * as api from './authApi';
import {
  type AuthCopyT,
  accountCopy,
  authGateCopy,
  fileRecoveryCopy,
  passkeyRecoveryCopy,
  signInCopy,
} from './authCopy';

const signInTestIds: SignInTestIds = {
  page: 'login-page',
  heading: 'login-title',
  notice: 'login-notice',
  usernameInput: 'login-username',
  passwordInput: 'login-password',
  submit: 'login-submit',
  forgotPassword: 'login-forgot-password',
  passkey: 'passkey-login',
  totpCodeInput: 'login-totp-code',
  totpSubmit: 'login-totp-submit',
  totpBack: 'login-totp-back',
  error: 'login-error',
};

const fileRecoveryTestIds: FileRecoveryTestIds = {
  page: 'recovery-page',
  heading: 'recovery-title',
  triggerStep: 'recovery-trigger-step',
  triggerCopy: 'recovery-trigger-copy',
  tokenStep: 'recovery-token-step',
  tokenCopy: 'recovery-token-copy',
  expires: 'recovery-expires',
  tokenInput: 'recovery-token',
  passwordInput: 'recovery-password',
  submit: 'recovery-submit',
  cancel: 'recovery-cancel',
  usePasskey: 'recovery-use-passkey',
  statusError: 'recovery-status-error',
  error: 'recovery-error',
  done: 'recovery-done',
  signIn: 'recovery-sign-in',
};

const passkeyRecoveryTestIds: PasskeyRecoveryTestIds = {
  page: 'passkey-recovery-page',
  heading: 'passkey-recovery-title',
  start: 'passkey-recovery-start',
  cancel: 'passkey-recovery-cancel',
  passwordInput: 'passkey-recovery-password',
  submit: 'passkey-recovery-submit',
  error: 'passkey-recovery-error',
  done: 'passkey-recovery-done',
  signIn: 'passkey-recovery-sign-in',
};

const accountTestIds: AccountTestIds = {
  page: 'account-section',
  heading: 'account-title',
  error: 'account-error',
  success: 'account-success',
  currentPasswordInput: 'account-current-password',
  confirm: 'account-confirm',
  cancel: 'account-cancel',
  passwordChange: 'account-password-change',
  newPasswordInput: 'account-new-password',
  passkeysList: 'passkey-list',
  passkeyRow: 'passkey-row',
  passkeyNameInput: 'passkey-name',
  passkeyAdd: 'passkey-add',
  totpStatus: 'totp-status',
  totpSetUp: 'totp-set-up',
  totpRemove: 'totp-remove',
  totpSecret: 'totp-secret',
  totpCodeInput: 'totp-code',
  signOut: 'account-sign-out',
};

/**
 * Setup first; then the session. A setup code the daemon could not write
 * (503) still shows the setup screen, which explains the host step instead
 * of a sign-in form for an account that does not exist yet. A session that
 * ended before this page load interrupts nobody, so the sign-in page says nothing.
 */
async function probe(signal: AbortSignal): Promise<GateState> {
  const store = useAuthStore.getState();
  const setup = await fetchSetupStatus();
  if (setup === null) {
    throw new Error('setup status unavailable');
  }
  store.setSetupError(setup.error);
  if (setup.error !== null || setup.status?.needsSetup) {
    return 'setup';
  }
  if (await probeSession(signal)) {
    store.markSignedIn();
    return 'signed-in';
  }
  if (store.isAuthenticated) {
    store.expireSession(null);
  }
  return 'signed-out';
}

export function createAuthGateAdapter(t: AuthCopyT): AuthGateAdapter {
  return {
    probe,
    copy: authGateCopy(t),
    testIds: { checking: 'auth-checking', unreachable: 'auth-unreachable', retry: 'auth-retry' },
  };
}

export function createSignInAdapter(t: AuthCopyT): SignInAdapter {
  return {
    async password({ username, password }, signal) {
      const login = await api.loginWithPassword(username, password, signal);
      return login === null
        ? { status: 'signed-in' }
        : { status: 'totp-required', challenge: login.mfaToken };
    },
    totp: ({ challenge, code }, signal) => api.loginWithTotp(challenge, code, signal),
    passkey: { begin: api.passkeyLoginBegin, finish: api.passkeyLoginFinish },
    copy: signInCopy(t),
    testIds: signInTestIds,
  };
}

export function createFileRecoveryAdapter(t: AuthCopyT): FileRecoveryAdapter {
  return {
    async status(signal): Promise<RecoveryStatus> {
      const body = await api.recoveryStatus(signal);
      if (!isRecoveryStatus(body)) {
        throw new Error('recovery status unreadable');
      }
      return body;
    },
    complete: ({ token, password }, signal) => api.recoveryComplete(token, password, signal),
    copy: fileRecoveryCopy(t),
    testIds: fileRecoveryTestIds,
  };
}

export function createPasskeyRecoveryAdapter(
  t: AuthCopyT,
  onSignIn: () => void,
): PasskeyRecoveryAdapter {
  return {
    begin: api.passkeyRecoveryBegin,
    finish: api.passkeyRecoveryFinish,
    complete: ({ grant, password }, signal) => api.passkeyRecoveryComplete(grant, password, signal),
    onSignIn,
    copy: passkeyRecoveryCopy(t),
    testIds: passkeyRecoveryTestIds,
  };
}

/**
 * Renders the QR code the daemon drew for the enrolment begun last; the
 * screens ask for it by the enrolment's URI.
 */
export function createTotpQr(): {
  remember(enrolment: api.TotpEnrolmentResponse): void;
  render(uri: string): ReactNode;
} {
  let drawn: { uri: string; png: string } | undefined;
  return {
    remember(enrolment) {
      drawn = { uri: enrolment.provisioningUri, png: enrolment.qrCodePngBase64 };
    },
    render(uri) {
      return drawn?.uri === uri ? (
        <img
          src={`data:image/png;base64,${drawn.png}`}
          alt=""
          className="h-48 w-48 rounded-lg border border-hairline bg-knob p-2"
          data-testid="totp-qr"
        />
      ) : null;
    },
  };
}

/**
 * Account security. `recheck` re-probes the gate: a password change that
 * could not keep this browser signed in, or a sign-out, sends it to sign-in.
 * `onTokensRevoked` follows a password change that revoked the API tokens.
 */
export function createAccountAdapter(
  t: AuthCopyT,
  recheck: () => void,
  onTokensRevoked: () => void,
): AccountAdapter {
  const qr = createTotpQr();
  return {
    async changePassword({ currentPassword, newPassword, revokeApiTokens = false }, signal) {
      const signedIn = await api.changePassword(
        currentPassword,
        newPassword,
        revokeApiTokens,
        signal,
      );
      // The daemon rotated this session, and CSRF tokens are keyed by it.
      invalidateCsrfToken();
      if (!signedIn) {
        useAuthStore.getState().expireSession(t('security:account.signInAgain'));
        recheck();
      } else if (revokeApiTokens) {
        onTokensRevoked();
      }
    },
    async signOut() {
      const store = useAuthStore.getState();
      await store.logout();
      const { logoutError } = useAuthStore.getState();
      if (logoutError !== null) {
        throw logoutError;
      }
    },
    passkeys: {
      list: api.passkeyList,
      begin: api.passkeyRegisterBegin,
      finish: api.passkeyRegisterFinish,
      rename: api.passkeyRename,
      remove: api.passkeyRemove,
    },
    totp: {
      enabled: api.totpEnabled,
      async begin(password, signal) {
        const enrolment = await api.totpBegin(password, signal);
        qr.remember(enrolment);
        return { secret: enrolment.secret, uri: enrolment.provisioningUri };
      },
      confirm: api.totpConfirm,
      remove: ({ password, code }, signal) => api.totpRemove(password, code, signal),
      renderQr: qr.render,
    },
    apiTokens: {
      async count(signal) {
        const { tokens } = await fetchTokens(signal);
        return tokens.filter((token) => !isExpired(token)).length;
      },
      staying: (count) => t('security:account.password.tokensStay', { count }),
      revokeAll: t('security:account.password.revokeTokens'),
      testId: 'account-revoke-tokens',
    },
    copy: accountCopy(t),
    testIds: accountTestIds,
  };
}
