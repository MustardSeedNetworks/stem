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
 * - 401 → refresh+retry once; only a failed refresh or a retry that is *still*
 *   401 expires the session (a retried 5xx/4xx is returned to the caller).
 * - 403 → if the body is `{code:"PERMISSION_DENIED"}` it's an authorization
 *   denial for a still-valid session (returned to the caller); any other 403
 *   (CSRF-invalid / unknown, which the server sends as plain text) is treated
 *   as session-invalid and expires the session.
 */

import { create } from 'zustand';
import { devtools } from 'zustand/middleware';
import i18n from '../i18n';
import { fetchWithCsrf, getCsrfToken, invalidateCsrfToken } from '../lib/csrf';
import { getQueryClient } from '../lib/queryClient';
import { loginWithPasskey } from '../lib/webauthn';
import { isValidAuthResponse } from '../types/api';
import { deadlineExpired, requestDeadline } from '../utils/http';

const AUTH_FLAG_KEY = 'stem-authenticated';

/** Server response for GET /api/v1/setup/status. */
export interface SetupStatus {
  needsSetup: boolean;
  username?: string;
  suggestedPassword?: string;
  /** Host file holding the setup token; the token itself is never served. */
  setupTokenFile?: string;
}

/** Server response for GET /api/v1/recovery/status. */
export interface RecoveryStatus {
  active: boolean;
  remainingTime?: number;
  instructions?: string;
}

/** Outcome of a login / MFA-verify attempt. */
export type LoginResult =
  | { status: 'ok' }
  | { status: 'mfa'; mfaToken: string; factor: string }
  | { status: 'error'; message: string };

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
      } catch {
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
    } catch {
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
  } catch {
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
  loginError: string | null;
  /** Set when sign-out could not be confirmed with the daemon. */
  logoutError: string | null;
  mfaPending: { mfaToken: string; factor: string } | null;
  setupStatus: SetupStatus | null;
  setupChecked: boolean;
  recoveryStatus: RecoveryStatus | null;
  showRecoveryForm: boolean;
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
   * Returns true on success. Does not surface loginError/loginLoading.
   */
  performLogin: (username: string, password: string) => Promise<boolean>;
  /**
   * Explicit user logout. The local session is torn down only once the daemon
   * has ended it, or says it was already over; otherwise logoutError is set and
   * the operator stays signed in, since showing signed-out over a live session
   * would be a lie.
   */
  logout: () => Promise<void>;
  clearLogoutError: () => void;
  /** Tear down the session locally (called by authFetch on 401/invalid 403). */
  expireSession: (message?: string) => void;
  setLoginError: (message: string | null) => void;
  setSetupStatus: (status: SetupStatus | null) => void;
  setRecoveryStatus: (status: RecoveryStatus | null) => void;
  setShowRecoveryForm: (show: boolean) => void;
  /** One-shot check of setup + recovery status on app load. */
  checkStatuses: () => Promise<void>;
}

export type AuthStore = AuthState & AuthActions;

/** Local teardown shared by logout + expireSession. */
function tearDownSession(set: (partial: Partial<AuthState>) => void, message: string | null): void {
  writeAuthFlag(false);
  // The daemon mints a fresh token per session; keeping the old one would send
  // a stale header on the next sign-in's first mutating request.
  invalidateCsrfToken();
  set({ isAuthenticated: false, mfaPending: null, loginError: message });
  // Cancel-then-clear so a late in-flight request can't repopulate the cache.
  void purgeQueryCache();
}

export const useAuthStore = create<AuthStore>()(
  devtools(
    (set, get) => ({
      isAuthenticated: readAuthFlag(),
      loginLoading: false,
      loginError: null,
      logoutError: null,
      mfaPending: null,
      setupStatus: null,
      setupChecked: false,
      recoveryStatus: null,
      showRecoveryForm: false,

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
            const message = (await response.text()) || 'Authentication failed';
            set({ loginError: message }, false, 'login/error');
            return { status: 'error', message };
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
            set({ loginError: 'Authentication failed' }, false, 'login/invalid');
            return { status: 'error', message: 'Authentication failed' };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'login/ok');
          return { status: 'ok' };
        } catch {
          const message = deadlineExpired(deadline)
            ? 'The authentication server did not respond. Check the connection and try again.'
            : 'Unable to reach authentication server.';
          set({ loginError: message }, false, 'login/network-error');
          return { status: 'error', message };
        } finally {
          set({ loginLoading: false }, false, 'login/done');
        }
      },

      verifyMfa: async (code): Promise<LoginResult> => {
        const pending = get().mfaPending;
        if (!pending) {
          return { status: 'error', message: 'No MFA challenge in progress.' };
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
            const message = (await response.text()) || 'Verification failed';
            set({ loginError: message }, false, 'verifyMfa/error');
            return { status: 'error', message };
          }
          const data = (await response.json()) as unknown;
          if (!isValidAuthResponse(data)) {
            set({ loginError: 'Verification failed' }, false, 'verifyMfa/invalid');
            return { status: 'error', message: 'Verification failed' };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, mfaPending: null, loginError: null }, false, 'verifyMfa/ok');
          return { status: 'ok' };
        } catch {
          const message = deadlineExpired(deadline)
            ? 'The verification endpoint did not respond. Check the connection and try again.'
            : 'Unable to reach verification endpoint.';
          set({ loginError: message }, false, 'verifyMfa/network-error');
          return { status: 'error', message };
        } finally {
          set({ loginLoading: false }, false, 'verifyMfa/done');
        }
      },

      passkeyLogin: async (): Promise<LoginResult> => {
        set({ loginLoading: true, loginError: null }, false, 'passkeyLogin/start');
        try {
          const data = await loginWithPasskey();
          if (!isValidAuthResponse(data)) {
            set({ loginError: 'Passkey sign-in failed' }, false, 'passkeyLogin/invalid');
            return { status: 'error', message: 'Passkey sign-in failed' };
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'passkeyLogin/ok');
          return { status: 'ok' };
        } catch (error) {
          const message = error instanceof Error ? error.message : 'Passkey sign-in failed';
          set({ loginError: message }, false, 'passkeyLogin/error');
          return { status: 'error', message };
        } finally {
          set({ loginLoading: false }, false, 'passkeyLogin/done');
        }
      },

      performLogin: async (username, password): Promise<boolean> => {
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
            return false;
          }
          const data = (await response.json()) as unknown;
          if (!isValidAuthResponse(data)) {
            return false;
          }
          writeAuthFlag(true);
          set({ isAuthenticated: true, loginError: null }, false, 'performLogin/ok');
          return true;
        } catch {
          return false;
        }
      },

      logout: async (): Promise<void> => {
        // Logout is state-changing and CSRF-checked (#87): endServerSession
        // sends it through fetchWithCsrf.
        if ((await endServerSession()) === 'unknown') {
          set({ logoutError: i18n.t('security:login.logoutFailed') }, false, 'logout/unconfirmed');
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

      setLoginError: (message) => set({ loginError: message }, false, 'setLoginError'),
      setSetupStatus: (status) => set({ setupStatus: status }, false, 'setSetupStatus'),
      setRecoveryStatus: (status) => set({ recoveryStatus: status }, false, 'setRecoveryStatus'),
      setShowRecoveryForm: (show) => set({ showRecoveryForm: show }, false, 'setShowRecoveryForm'),

      checkStatuses: async (): Promise<void> => {
        try {
          const setupResponse = await fetch('/api/v1/setup/status', {
            method: 'GET',
            credentials: 'include',
          });
          if (setupResponse.ok) {
            set(
              { setupStatus: (await setupResponse.json()) as SetupStatus },
              false,
              'checkStatuses/setup',
            );
          }
          const recoveryResponse = await fetch('/api/v1/recovery/status', {
            method: 'GET',
            credentials: 'include',
          });
          if (recoveryResponse.ok) {
            set(
              { recoveryStatus: (await recoveryResponse.json()) as RecoveryStatus },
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
    throw new Error('Not authenticated');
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
    if (refreshed) {
      const retry = await send();
      // Only a retry that is *still* 401 means the session is truly gone; any
      // other status (incl. 5xx/4xx) is the caller's to handle.
      if (retry.status !== 401) {
        return retry;
      }
    }
    expireSession();
    throw new Error('Unauthorized');
  }

  if (response.status === 403) {
    // A still-valid session that simply lacks permission must NOT be logged
    // out. The server sends authorization denials as JSON {code:"PERMISSION_
    // DENIED"}; CSRF/unknown 403s arrive as plain text and are session-invalid.
    let code: string | undefined;
    try {
      code = ((await response.clone().json()) as { code?: string }).code;
    } catch {
      // Non-JSON body (e.g. CSRF plain-text rejection) — treat as invalid.
    }
    if (code === 'PERMISSION_DENIED') {
      return response;
    }
    if (mutating) {
      // The daemon rotates the CSRF token on login, so a token minted before a
      // re-login is stale. One retry with a fresh token is the difference
      // between "your session rotated" and "the button signed you out".
      invalidateCsrfToken();
      const retry = await send();
      if (retry.status !== 403) {
        return retry;
      }
    }
    expireSession('Access forbidden. Please sign in again.');
    throw new Error('Forbidden');
  }

  return response;
}
