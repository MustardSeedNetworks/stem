/**
 * Auth Store
 *
 * Zustand store for authentication state and the authenticated-fetch primitive
 * (stage 3 of the App.tsx decomposition). Security-sensitive; cross-model
 * reviewed. Key invariants:
 *
 * - Tokens live in httpOnly cookies — JS never reads or stores them. We only
 *   track a boolean `isAuthenticated` flag, mirrored to localStorage so a
 *   reload restores the signed-in shell. Every request uses
 *   `credentials: 'include'`.
 * - NOT persisted via Zustand (the localStorage flag is the only persisted bit).
 * - `refreshAccessToken` is single-flight: concurrent 401s share one in-flight
 *   refresh, so one failed refresh can't expire a session another request just
 *   renewed. A 401 for a request sent before the last refresh retries without
 *   refreshing again.
 * - On logout/expiry we `cancelQueries()` THEN `clear()` the React Query cache,
 *   so a request in flight at logout cannot resolve afterwards and repopulate
 *   cross-session data.
 * - 401 → refresh+retry once; only a retry that is *still* 401 expires the
 *   session (a retried 5xx/4xx is returned to the caller). The retry runs even
 *   when this tab's refresh is refused: refresh tokens rotate, and another tab
 *   that refreshed first leaves the shared cookies holding a live session.
 * - 403 never signs the operator out: a dead session is a 401. A mutating 403
 *   is most often a stale CSRF token (the daemon rotates it on login), so the
 *   token is dropped and the request retried once with a fresh one; whatever
 *   the retry returns goes to the caller. A read's 403 is returned as it is.
 *   Either way the caller shows why (see lib/apiError.ts).
 */

import { type HostStep, isHostStep } from '@mustardseednetworks/auth-ui/hoststep';
import { create } from 'zustand';
import { devtools } from 'zustand/middleware';
import i18n from '../i18n';
import {
  type ApiError,
  type ApiFailure,
  clientFailure,
  deadlineFailure,
  failureFromResponse,
  toActionError,
} from '../lib/apiError';
import { fetchWithCsrf, getCsrfToken, invalidateCsrfToken } from '../lib/csrf';
import { getQueryClient } from '../lib/queryClient';
import { loginWithPasskey } from '../lib/webauthn';
import { isValidAuthResponse } from '../types/api';
import { deadlineExpired, requestDeadline } from '../utils/http';
import { logWarn } from '../utils/logger';

const AUTH_FLAG_KEY = 'stem-authenticated';

/** Server response for GET /api/v1/setup/status. */
export interface SetupStatus {
  needsSetup: boolean;
  username?: string;
  suggestedPassword?: string;
  /** How an administrator on the host reads the setup token; the token itself is never served. */
  setupCodeStep?: HostStep;
}

/** Server response for GET /api/v1/recovery/status. */
export interface RecoveryStatus {
  active: boolean;
  remainingTime?: number;
  /** Creates the trigger file that asks the host for a recovery token. */
  triggerStep?: HostStep;
  /** Prints the outstanding token, while one is. */
  tokenStep?: HostStep;
}

/** A host step the pages can render, or none: the command is shown verbatim. */
function hostStep(value: unknown): HostStep | undefined {
  return isHostStep(value) ? value : undefined;
}

/** Outcome of a login / MFA-verify attempt. */
export type LoginResult =
  | { status: 'ok' }
  | { status: 'mfa'; mfaToken: string; factor: string }
  | { status: 'error'; error: ApiError };

function readAuthFlag(): boolean {
  return typeof window !== 'undefined' && window.localStorage.getItem(AUTH_FLAG_KEY) === 'true';
}

function writeAuthFlag(value: boolean): void {
  if (typeof window === 'undefined') {
    return;
  }
  if (value) {
    window.localStorage.setItem(AUTH_FLAG_KEY, 'true');
  } else {
    window.localStorage.removeItem(AUTH_FLAG_KEY);
  }
}

// Single-flight refresh: all concurrent 401s await the same in-flight promise.
let refreshPromise: Promise<boolean> | null = null;
// Bumped by every successful refresh. A 401 can arrive after the refresh that
// already cured it: the request went out with the expired cookie, and the
// single-flight promise has since settled. Refreshing again would present the
// new access token, and the daemon CSRF-checks a refresh that carries one, so
// the header-less second refresh is refused and the user is signed out (#1455).
// Such a 401 retries instead.
let refreshGeneration = 0;

function refreshAccessToken(): Promise<boolean> {
  if (!refreshPromise) {
    refreshPromise = (async (): Promise<boolean> => {
      try {
        // Refresh token is in an httpOnly cookie, sent automatically.
        const response = await fetch('/api/v1/auth/refresh', {
          method: 'POST',
          credentials: 'include',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({}),
        });
        if (response.ok) {
          // The daemon keys CSRF tokens by sha256(bearer), so the new access
          // token lands on a session key that holds no token. Dropping the
          // cache here — inside the single-flight promise, before it resolves —
          // means every waiter woken by this refresh re-fetches, rather than
          // retrying with a token the daemon will 403 (#1315).
          invalidateCsrfToken();
          refreshGeneration += 1;
        }
        return response.ok;
      } catch (error) {
        logWarn('Session refresh did not reach the daemon', {
          component: 'auth-store',
          additionalData: { error: error instanceof Error ? error.message : 'request failed' },
        });
        return false;
      }
    })().finally(() => {
      refreshPromise = null;
    });
  }
  return refreshPromise;
}

type ServerLogout = 'ended' | 'dead' | 'unknown';

/**
 * Ends the server session. 'ended': the daemon revoked it. 'dead': the daemon
 * says there is no live session to end (the refresh token is refused too).
 * 'unknown': the daemon could not be reached or refused for another reason, so
 * the session may still be live. An expired access token shows as a 401 from
 * logout, or from the CSRF-token fetch before it: refresh once and sign out
 * again.
 */
async function endServerSession(): Promise<ServerLogout> {
  // The logout's status, or 0 when it got no answer (including a CSRF-token
  // fetch the daemon refused).
  const attempt = async (): Promise<number> => {
    try {
      return (await fetchWithCsrf('/api/v1/auth/logout', { method: 'POST' })).status;
    } catch (error) {
      logWarn('Sign-out did not reach the daemon', {
        component: 'auth-store',
        additionalData: { error: error instanceof Error ? error.message : 'request failed' },
      });
      return 0;
    }
  };
  const first = await attempt();
  if (first >= 200 && first < 300) {
    return 'ended';
  }
  if (first !== 401 && first !== 0) {
    return 'unknown';
  }
  let refreshed: Response;
  try {
    refreshed = await fetch('/api/v1/auth/refresh', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({}),
    });
  } catch (error) {
    logWarn('Session refresh before sign-out did not reach the daemon', {
      component: 'auth-store',
      additionalData: { error: error instanceof Error ? error.message : 'request failed' },
    });
    return 'unknown';
  }
  if (refreshed.status === 401) {
    return 'dead';
  }
  if (!refreshed.ok) {
    return 'unknown';
  }
  invalidateCsrfToken();
  const second = await attempt();
  return second >= 200 && second < 300 ? 'ended' : 'unknown';
}

/** Cancel in-flight queries, then clear the cache (order matters — see header). */
async function purgeQueryCache(): Promise<void> {
  const queryClient = getQueryClient();
  await queryClient.cancelQueries();
  queryClient.clear();
}

interface AuthState {
  isAuthenticated: boolean;
  loginLoading: boolean;
  /** Why the last sign-in attempt failed. */
  loginError: ApiError | null;
  /** Information for the sign-in screen that is not a failure: session ended, password reset. */
  loginNotice: string | null;
  /** Set when sign-out could not be confirmed with the daemon. */
  logoutError: ApiError | null;
  mfaPending: { mfaToken: string; factor: string } | null;
  setupStatus: SetupStatus | null;
  setupChecked: boolean;
  recoveryStatus: RecoveryStatus | null;
  showRecoveryForm: boolean;
  /** startedAt of the daemon an administrator asked to restart; null when none is under way. */
  restartingSince: string | null;
}

interface AuthActions {
  /** Username/password login. Resolves to ok | mfa-required | error. */
  login: (username: string, password: string) => Promise<LoginResult>;
  /** Complete an MFA challenge with a TOTP code. */
  verifyMfa: (code: string) => Promise<LoginResult>;
  /** Sign in with an enrolled passkey. */
  passkeyLogin: () => Promise<LoginResult>;
  /** Abandon an in-progress MFA challenge ("Use different account"). */
  cancelMfa: () => void;
  /**
   * Silent login used by the setup wizard once it has provisioned an admin.
   * Does not surface loginError/loginLoading; the caller shows the failure.
   */
  performLogin: (username: string, password: string) => Promise<PerformLoginResult>;
  /**
   * Explicit user logout. The local session is torn down only once the daemon
   * has ended it, or says it was already over; otherwise logoutError is set and
   * the operator stays signed in, since showing signed-out over a live session
   * would be a lie.
   */
  logout: () => Promise<void>;
  clearLogoutError: () => void;
  /** Tear down the session locally (called by authFetch on a dead session). */
  expireSession: (message?: string) => void;
  setLoginNotice: (message: string | null) => void;
  /** Drop the last sign-in failure once the operator edits what failed. */
  clearLoginError: () => void;
  setSetupStatus: (status: SetupStatus | null) => void;
  setRecoveryStatus: (status: RecoveryStatus | null) => void;
  setShowRecoveryForm: (show: boolean) => void;
  /** One-shot check of setup + recovery status on app load. */
  checkStatuses: () => Promise<void>;
  /** The daemon accepted a restart: show the restart screen until it is back. */
  beginRestart: (since: string) => void;
  /** The restarted daemon answers: every session ended with the old one, so sign in. */
  finishRestart: () => void;
}

export type PerformLoginResult = { ok: true } | { ok: false; error: ApiError };

export type AuthStore = AuthState & AuthActions;

/** A 200 whose body is not the sign-in reply: the daemon answered, but not with a session. */
function unreadableReply(what: string): ApiError {
  return {
    code: 'internal',
    message: i18n.t('security:login.unreadableReply', { what }),
    hint: i18n.t('security:login.unreadableReplyHint'),
  };
}

/** Local teardown shared by logout + expireSession. */
function tearDownSession(set: (partial: Partial<AuthState>) => void, message: string | null): void {
  writeAuthFlag(false);
  // The daemon mints a fresh token per session; keeping the old one would send
  // a stale header on the next sign-in's first mutating request.
  invalidateCsrfToken();
  set({ isAuthenticated: false, mfaPending: null, loginError: null, loginNotice: message });
  // Cancel-then-clear so a late in-flight request can't repopulate the cache.
  void purgeQueryCache();
}

export const useAuthStore = create<AuthStore>()(
  devtools(
    (set, get) => ({
      isAuthenticated: readAuthFlag(),
      loginLoading: false,
      loginError: null,
      loginNotice: null,
      logoutError: null,
      mfaPending: null,
      setupStatus: null,
      setupChecked: false,
      recoveryStatus: null,
      showRecoveryForm: false,
      restartingSince: null,

      login: async (username, password): Promise<LoginResult> => {
        set({ loginLoading: true, loginError: null }, false, 'login/start');
        // Declared outside the try so the catch can consult it.
        const deadline = requestDeadline();
        try {
          const response = await fetch('/api/v1/auth/login', {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username, password }),
            signal: deadline,
          });
          if (!response.ok) {
            const error = await failureFromResponse(response);
            set({ loginError: error }, false, 'login/error');
            return { status: 'error', error };
          }
          const data = (await response.json()) as unknown;
          if (
            typeof data === 'object' &&
            data !== null &&
            (data as { mfaRequired?: unknown }).mfaRequired === true
          ) {
            const mfa = data as { mfaToken: string; factor: string };
            set({ mfaPending: { mfaToken: mfa.mfaToken, factor: mfa.factor } }, false, 'login/mfa');
            return { status: 'mfa', mfaToken: mfa.mfaToken, factor: mfa.factor };
          }
          if (!isValidAuthResponse(data)) {
            const error = unreadableReply('Authentication failed');
            set({ loginError: error }, false, 'login/invalid');
            return { status: 'error', error };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'login/ok');
          return { status: 'ok' };
        } catch (thrown) {
          const error = deadlineExpired(deadline) ? deadlineFailure().error : toActionError(thrown);
          set({ loginError: error }, false, 'login/network-error');
          return { status: 'error', error };
        } finally {
          set({ loginLoading: false }, false, 'login/done');
        }
      },

      verifyMfa: async (code): Promise<LoginResult> => {
        const pending = get().mfaPending;
        if (!pending) {
          return {
            status: 'error',
            error: {
              code: 'precondition',
              message: i18n.t('security:login.noMfaChallenge'),
              hint: i18n.t('security:login.noMfaChallengeHint'),
            },
          };
        }
        set({ loginLoading: true, loginError: null }, false, 'verifyMfa/start');
        const deadline = requestDeadline();
        try {
          const response = await fetch('/api/v1/auth/login/totp', {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ mfaToken: pending.mfaToken, code }),
            signal: deadline,
          });
          if (!response.ok) {
            const error = await failureFromResponse(response);
            set({ loginError: error }, false, 'verifyMfa/error');
            return { status: 'error', error };
          }
          const data = (await response.json()) as unknown;
          if (!isValidAuthResponse(data)) {
            const error = unreadableReply('Verification failed');
            set({ loginError: error }, false, 'verifyMfa/invalid');
            return { status: 'error', error };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, mfaPending: null, loginError: null }, false, 'verifyMfa/ok');
          return { status: 'ok' };
        } catch (thrown) {
          const error = deadlineExpired(deadline) ? deadlineFailure().error : toActionError(thrown);
          set({ loginError: error }, false, 'verifyMfa/network-error');
          return { status: 'error', error };
        } finally {
          set({ loginLoading: false }, false, 'verifyMfa/done');
        }
      },

      passkeyLogin: async (): Promise<LoginResult> => {
        set({ loginLoading: true, loginError: null }, false, 'passkeyLogin/start');
        try {
          const data = await loginWithPasskey();
          if (!isValidAuthResponse(data)) {
            const error = unreadableReply('Passkey sign-in failed');
            set({ loginError: error }, false, 'passkeyLogin/invalid');
            return { status: 'error', error };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'passkeyLogin/ok');
          return { status: 'ok' };
        } catch (thrown) {
          const error = toActionError(thrown);
          set({ loginError: error }, false, 'passkeyLogin/error');
          return { status: 'error', error };
        } finally {
          set({ loginLoading: false }, false, 'passkeyLogin/done');
        }
      },

      performLogin: async (username, password): Promise<PerformLoginResult> => {
        // The failure goes to the sign-in screen's error, which the setup wizard
        // hands over to; the caller does not have to show it.
        const fail = (error: ApiError): PerformLoginResult => {
          set({ loginError: error }, false, 'performLogin/error');
          return { ok: false, error };
        };
        const deadline = requestDeadline();
        try {
          const response = await fetch('/api/v1/auth/login', {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username, password }),
            signal: deadline,
          });
          if (!response.ok) {
            return fail(await failureFromResponse(response));
          }
          const data = (await response.json()) as unknown;
          if (!isValidAuthResponse(data)) {
            return fail(unreadableReply('Authentication failed'));
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'performLogin/ok');
          return { ok: true };
        } catch (thrown) {
          return fail(deadlineExpired(deadline) ? deadlineFailure().error : toActionError(thrown));
        }
      },

      logout: async (): Promise<void> => {
        // Logout is state-changing and CSRF-checked (#87): endServerSession
        // sends it through fetchWithCsrf.
        if ((await endServerSession()) === 'unknown') {
          set(
            {
              logoutError: {
                code: 'unavailable',
                message: i18n.t('security:login.logoutFailed'),
                hint: i18n.t('security:login.logoutFailedHint'),
              },
            },
            false,
            'logout/unconfirmed',
          );
          return;
        }
        set({ logoutError: null }, false, 'logout/ok');
        tearDownSession(set, null);
      },

      clearLogoutError: () => set({ logoutError: null }, false, 'clearLogoutError'),

      expireSession: (message = i18n.t('security:login.sessionExpired')): void => {
        tearDownSession(set, message);
      },

      cancelMfa: () => set({ mfaPending: null, loginError: null }, false, 'cancelMfa'),

      clearLoginError: () => set({ loginError: null }, false, 'clearLoginError'),
      setLoginNotice: (message) => set({ loginNotice: message }, false, 'setLoginNotice'),
      setSetupStatus: (status) => set({ setupStatus: status }, false, 'setSetupStatus'),
      setRecoveryStatus: (status) => set({ recoveryStatus: status }, false, 'setRecoveryStatus'),
      setShowRecoveryForm: (show) => set({ showRecoveryForm: show }, false, 'setShowRecoveryForm'),

      beginRestart: (since) => set({ restartingSince: since }, false, 'restart/begin'),
      finishRestart: (): void => {
        set({ restartingSince: null }, false, 'restart/finish');
        tearDownSession(set, i18n.t('security:login.restarted'));
      },

      checkStatuses: async (): Promise<void> => {
        try {
          const setupResponse = await fetch('/api/v1/setup/status', {
            method: 'GET',
            credentials: 'include',
          });
          if (setupResponse.ok) {
            const setup = (await setupResponse.json()) as SetupStatus;
            set(
              { setupStatus: { ...setup, setupCodeStep: hostStep(setup.setupCodeStep) } },
              false,
              'checkStatuses/setup',
            );
          }
          const recoveryResponse = await fetch('/api/v1/recovery/status', {
            method: 'GET',
            credentials: 'include',
          });
          if (recoveryResponse.ok) {
            const recovery = (await recoveryResponse.json()) as RecoveryStatus;
            set(
              {
                recoveryStatus: {
                  ...recovery,
                  triggerStep: hostStep(recovery.triggerStep),
                  tokenStep: hostStep(recovery.tokenStep),
                },
              },
              false,
              'checkStatuses/recovery',
            );
          }
        } finally {
          set({ setupChecked: true }, false, 'checkStatuses/done');
        }
      },
    }),
    { name: 'auth-store' },
  ),
);

/** The failure authFetch throws when there is no live session; the sign-in screen takes over. */
function sessionFailure(message: string): ApiFailure {
  return clientFailure('unauthenticated', message, i18n.t('errors:auth.sessionExpired'));
}

/** Methods the CSRF middleware lets through unvalidated (internal/auth/csrf.go). */
const SAFE_METHODS = new Set(['GET', 'HEAD', 'OPTIONS', 'TRACE']);

/**
 * Authenticated fetch — module-level so React Query queryFns (and mutations)
 * can call it without closing over a component callback. Reads/writes auth
 * state through the store. Always sends cookies; never touches tokens.
 *
 * Pass React Query's `signal` through `init` so requests abort on unmount /
 * query cancellation (and on logout's cancelQueries()).
 */
export async function authFetch(input: RequestInfo, init: RequestInit = {}): Promise<Response> {
  const { isAuthenticated, expireSession } = useAuthStore.getState();
  if (!isAuthenticated) {
    throw sessionFailure('Not authenticated');
  }

  const headers = new Headers(init.headers ?? {});
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  // Every mutating route is behind the per-session CSRF manager, and the
  // exempt list holds only pre-session endpoints (internal/auth/csrf.go). A
  // POST without the header is answered 403 with a plain-text body, which the
  // 403 branch below then reads as a dead session — so before this, Start and
  // Stop did not merely fail, they signed the operator out (#1080).
  const mutating = !SAFE_METHODS.has((init.method ?? 'GET').toUpperCase());
  const send = async (): Promise<Response> => {
    if (mutating) {
      headers.set('X-Csrf-Token', await getCsrfToken());
    }
    return fetch(input, { ...init, headers, credentials: 'include' });
  };

  const sentAt = refreshGeneration;
  const response = await send();

  if (response.status === 401) {
    const refreshed = refreshGeneration !== sentAt || (await refreshAccessToken());
    // Each refresh token works once. When another tab refreshed first, this
    // tab's refresh is refused although the shared cookies now hold a live
    // session, so a refused refresh still gets one retry before signing out.
    const retry = refreshed
      ? await send()
      : await send().catch((error: unknown) => {
          // The session is gone after all (its CSRF-token fetch was refused);
          // the sign-out below says so.
          logWarn('Retry after a refused session refresh did not complete', {
            component: 'auth-store',
            additionalData: { error: error instanceof Error ? error.message : 'request failed' },
          });
          return null;
        });
    // Only a retry that is *still* 401 means the session is truly gone; any
    // other status (incl. 5xx/4xx) is the caller's to handle.
    if (retry && retry.status !== 401) {
      return retry;
    }
    expireSession();
    throw sessionFailure('Unauthorized');
  }

  if (response.status === 403) {
    // Never a sign-out: a dead session is a 401, handled above. A write's 403 is
    // usually a CSRF token minted before a re-login, so one retry with a fresh
    // token separates "your session rotated" from "you may not do this", and
    // whatever the retry returns is the caller's to show. A read has no token
    // to refresh and is returned as it is.
    // A refusal that names a field is the daemon's answer, not a stale token:
    // a wrong step-up password, or a guarded action without its step-up.
    // Retrying the first counts another failure toward the account lock; the
    // second would present a token the first attempt already spent.
    if (mutating && !(await namesField(response))) {
      invalidateCsrfToken();
      return send();
    }
  }

  return response;
}

/** Whether a failure body names the input it refuses. Leaves response unread. */
async function namesField(response: Response): Promise<boolean> {
  const failure = await failureFromResponse(response.clone());
  return typeof failure.field === 'string' && failure.field !== '';
}
