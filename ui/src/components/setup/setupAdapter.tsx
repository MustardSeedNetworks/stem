/**
 * Stem's half of the shared first-run wizard (auth-ui `setup`, FR-F2): the
 * setup endpoints, the sign-in that follows the claim, the second-factor
 * enrolment APIs and every string, translated. The wizard owns the steps and
 * their order.
 */

import {
  isSetupStatus,
  type SetupCompleteRequest,
  type SetupStatus,
} from '@mustardseednetworks/auth-ui/firstrun';
import type {
  ProductStep,
  SetupAdapter,
  SetupClaimOutcome,
  SetupCopy,
  SetupTestIds,
} from '@mustardseednetworks/auth-ui/setup';
import type { TFunction } from 'i18next';
import { deadlineFailure, failureFromResponse, toActionError } from '../../lib/apiError';
import { registrationAPI } from '../../lib/webauthn-register';
import type { PerformLoginResult } from '../../stores/auth-store';
import { deadlineExpired, requestDeadline } from '../../utils/http';
import { mfaApi } from '../account/mfaApi';
import { interfaceReadiness } from './interfaceReadiness';

export const SETUP_STATUS_ENDPOINT = '/api/v1/setup/status';
export const SETUP_COMPLETE_ENDPOINT = '/api/v1/setup/complete';

// Every test ID is setup-<name>; the E2E spec and the tests find the steps by them.
const id = (name: string): string => `setup-${name}`;

export const setupTestIds: SetupTestIds = {
  wizard: id('wizard'),
  progress: id('progress'),
  loading: id('loading'),
  statusError: id('status-error'),
  retry: id('retry'),
  stepHeading: id('step-heading'),
  codeInput: id('code'),
  codeStep: id('code-step'),
  usernameInput: id('username'),
  passwordInput: id('password'),
  accountContinue: id('account-continue'),
  updatesOn: id('updates-on'),
  updatesOff: id('updates-off'),
  updatesBack: id('updates-back'),
  updatesSubmit: id('submit'),
  stepError: id('error'),
  totpStart: id('totp-start'),
  passkeyStart: id('passkey-start'),
  secureSkip: id('secure-skip'),
  totpSecret: id('totp-secret'),
  totpCodeInput: id('totp-code'),
  totpConfirm: id('totp-confirm'),
  secureContinue: id('secure-continue'),
  readinessItem: id('readiness-item'),
  readinessApprove: id('readiness-approve'),
  readinessPassword: id('readiness-password'),
  readinessApproveSubmit: id('readiness-approve-submit'),
  readinessRecheck: id('readiness-recheck'),
  readinessContinue: id('readiness-continue'),
  productStep: id('product-step'),
};

export type SetupT = TFunction<readonly ['setup', 'security']>;

export function setupCopy(t: SetupT): SetupCopy {
  return {
    progress: t('setup:stepsLabel'),
    stepOf: (step, total) => t('setup:stepOf', { step, total }),
    loading: t('setup:loading'),
    continue: t('setup:continue'),
    back: t('setup:back'),
    retry: t('setup:retry'),
    statusErrorTitle: t('setup:statusErrorTitle'),
    rateLimited: (seconds) =>
      seconds === undefined
        ? t('setup:rateLimitedNoWait')
        : t('setup:rateLimited', { count: seconds }),
    account: {
      title: t('setup:account.title'),
      intro: t('setup:account.intro'),
      code: t('setup:account.code'),
      codeStep: {
        posix: t('setup:account.codeStep.posix'),
        'powershell-admin': t('setup:account.codeStep.powershellAdmin'),
      },
      codeFromLink: t('setup:account.codeFromLink'),
      expires: (at) =>
        t('setup:account.expires', {
          time: at.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
        }),
      username: t('setup:account.username'),
      password: t('setup:account.password'),
      passwordHint: t('setup:account.passwordHint'),
      required: t('setup:account.required'),
    },
    updates: {
      title: t('setup:updates.title'),
      label: t('setup:updates.label'),
      on: t('setup:updates.on'),
      onDescription: t('setup:updates.onDescription'),
      off: t('setup:updates.off'),
      offDescription: t('setup:updates.offDescription'),
      submit: t('setup:updates.submit'),
    },
    secure: {
      title: t('setup:secure.title'),
      intro: t('setup:secure.intro'),
      totp: t('setup:secure.totp'),
      passkey: t('setup:secure.passkey'),
      skip: t('setup:secure.skip'),
      totpSecret: t('setup:secure.totpSecret'),
      totpCode: t('setup:secure.totpCode'),
      totpConfirm: t('setup:secure.totpConfirm'),
      totpDone: t('setup:secure.totpDone'),
      passkeyDone: t('setup:secure.passkeyDone'),
      passkeyUnsupported: t('setup:secure.passkeyUnsupported'),
      passkeyCancelled: t('setup:secure.passkeyCancelled'),
    },
    readiness: {
      title: t('setup:readiness.title'),
      intro: t('setup:readiness.intro'),
      allReady: t('setup:readiness.allReady'),
      pending: t('setup:readiness.pending'),
      state: {
        ready: t('setup:readiness.state.ready'),
        missing: t('setup:readiness.state.missing'),
        approve: t('setup:readiness.state.approve'),
        consent: t('setup:readiness.state.consent'),
      },
      installer: t('setup:readiness.installer'),
      approve: t('setup:readiness.approve'),
      approvePassword: t('setup:readiness.approvePassword'),
      approveSubmit: t('setup:readiness.approveSubmit'),
      consentOn: (os) => t('setup:readiness.consentOn', { os }),
      openSettings: t('setup:readiness.openSettings'),
      recheck: t('setup:readiness.recheck'),
    },
  };
}

/**
 * Runs one request under the caller's signal and the request deadline, and
 * rejects with the daemon's ApiError: the wizard shows what it rejects with.
 */
async function request(url: string, init: RequestInit, signal: AbortSignal): Promise<Response> {
  const deadline = requestDeadline();
  try {
    const response = await fetch(url, {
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

/** Rejects with the ApiError the wizard can show, not the helper's ApiFailure. */
async function asApiError<T>(work: Promise<T>): Promise<T> {
  try {
    return await work;
  } catch (thrown) {
    throw toActionError(thrown);
  }
}

export interface SetupAdapterOptions {
  t: SetupT;
  /** Signs the new administrator in; a failure leaves its reason on the sign-in screen. */
  signIn: (username: string, password: string) => Promise<PerformLoginResult>;
  productSteps: readonly ProductStep[];
  onAlreadySetUp: () => void;
  onComplete: (outcome: SetupClaimOutcome) => void;
}

export function createSetupAdapter(options: SetupAdapterOptions): SetupAdapter {
  const { t, signIn } = options;
  // The QR code the daemon drew for the enrolment begun last; the wizard asks
  // for it by the enrolment's URI.
  let totpQr: { uri: string; png: string } | undefined;

  return {
    async status(signal): Promise<SetupStatus> {
      const body: unknown = await (await request(SETUP_STATUS_ENDPOINT, {}, signal)).json();
      if (!isSetupStatus(body)) {
        throw {
          code: 'internal',
          message: t('setup:statusUnreadable'),
          hint: t('security:login.unreadableReplyHint'),
        };
      }
      return body;
    },

    async complete(req: SetupCompleteRequest, signal): Promise<SetupClaimOutcome> {
      await request(
        SETUP_COMPLETE_ENDPOINT,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(req),
        },
        signal,
      );
      const signedIn = await signIn(req.username, req.password);
      return signedIn.ok ? 'signed-in' : 'claimed';
    },

    totp: {
      async begin() {
        const enrolment = await asApiError(mfaApi.totpSetup());
        totpQr = { uri: enrolment.provisioningUri, png: enrolment.qrCodePngBase64 };
        return { secret: enrolment.secret, uri: enrolment.provisioningUri };
      },
      async confirm(code) {
        await asApiError(mfaApi.totpVerify(code));
      },
      renderQr(uri) {
        return totpQr?.uri === uri ? (
          <img
            src={`data:image/png;base64,${totpQr.png}`}
            alt=""
            className="h-48 w-48 rounded-lg border border-hairline bg-knob p-2"
            data-testid="setup-totp-qr"
          />
        ) : null;
      },
    },

    passkey: {
      async begin() {
        return (await asApiError(registrationAPI.begin())).publicKey;
      },
      async finish(credential) {
        await asApiError(registrationAPI.finish(credential));
      },
    },

    readiness: interfaceReadiness({
      title: (name) => t('setup:readiness.interfaceTitle', { name }),
      detail: t('setup:readiness.interfaceDetail'),
    }),

    productSteps: options.productSteps,
    onAlreadySetUp: options.onAlreadySetUp,
    onComplete: options.onComplete,
    copy: setupCopy(t),
    testIds: setupTestIds,
  };
}
