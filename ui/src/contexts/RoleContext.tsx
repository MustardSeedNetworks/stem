/**
 * RoleContext — global stem role (Reflector vs Test Master).
 *
 * A single stem instance runs in exactly one role at a time. The role
 * is selected on first boot (Setup Wizard) and can be switched at any
 * time via the header RoleChip. The daemon keeps it, across restarts too;
 * once signed in the provider reads it. localStorage (`stem-role`) only
 * holds what this browser last saw, so a reload does not flash the other
 * role before the daemon answers.
 *
 * setRole now wires through to the backend POST /api/v1/mode endpoint.
 * On success local state and localStorage are updated; on failure
 * local state is unchanged and an inline error is surfaced via
 * roleSwitchError so the chip can render a dismissable error tag. An
 * in-flight switch sets isSwitchingRole so the chip can show a
 * spinner.
 *
 * The signature of setRole stays `(role: StemRole) => void` rather
 * than returning a Promise: callers (RoleChip, RoleGuard, ReflectorPage)
 * fire-and-forget the switch and react to state
 * changes, which avoids forcing every consumer to thread async.
 */
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import * as v from 'valibot';

import {
  DEFAULT_ROLE,
  isStemRole,
  type ModeUpdateResponse,
  parseModeUpdateResponse,
  type StemRole,
  StemRoleSchema,
} from '@/schemas/role';
import i18n from '../i18n';
import { type ApiError, failureFromResponse, toActionError } from '../lib/apiError';
import { authFetch, useAuthStore } from '../stores/auth-store';
import { logWarn } from '../utils/logger';

export type { DEFAULT_ROLE, ModeUpdateResponse, StemRole };

export const ROLE_STORAGE_KEY = 'stem-role';
export const ROLE_ENDPOINT = '/api/v1/mode';

function readPersistedRole(): StemRole {
  if (typeof window === 'undefined') {
    return DEFAULT_ROLE;
  }
  const raw = window.localStorage.getItem(ROLE_STORAGE_KEY);
  return isStemRole(raw) ? raw : DEFAULT_ROLE;
}

/** The role the daemon runs in, or undefined when it did not say. */
async function readDaemonRole(): Promise<StemRole | undefined> {
  const response = await authFetch(ROLE_ENDPOINT);
  if (!response.ok) {
    throw new Error(`status ${response.status}`);
  }
  const reply = v.safeParse(v.object({ mode: StemRoleSchema }), await readJson(response));
  return reply.success ? reply.output.mode : undefined;
}

/**
 * Result of a single mode-switch attempt. The provider translates this
 * back into context state (`role`, `roleSwitchError`).
 */
type SwitchResult =
  | { kind: 'ok'; mode: StemRole; notSaved: boolean }
  | { kind: 'error'; error: RoleSwitchError }
  | { kind: 'cancelled' };

/**
 * Why the last switch failed: the daemon's reason and next step, or the
 * transport failure. A 200 whose body is not a mode reply has no reason of its
 * own and is described from the locale.
 */
export type RoleSwitchError = ApiError;

function failed(error: ApiError): SwitchResult {
  return { kind: 'error', error };
}

async function readJson(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch (error) {
    logWarn('mode-reply-not-json', {
      component: 'RoleContext',
      additionalData: { error: error instanceof Error ? error.message : 'parse failed' },
    });
    return undefined;
  }
}

async function requestModeSwitch(next: StemRole): Promise<SwitchResult> {
  let response: Response;
  try {
    // authFetch, not fetchWithCsrf: /api/v1/mode is auth: true as well as a
    // mutating route behind the CSRF manager. authFetch attaches the CSRF
    // header and, unlike fetchWithCsrf, refreshes the access token on a 401
    // and retries — without it a role switch on an expired access token
    // failed outright where every other authenticated mutation succeeds
    // (#1318). It throws rather than returning on a dead session; the caller
    // below turns that into roleSwitchError.
    response = await authFetch(ROLE_ENDPOINT, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
      },
      body: JSON.stringify({ mode: next }),
    });
  } catch (err: unknown) {
    return failed(toActionError(err));
  }

  if (!response.ok) {
    return failed(await failureFromResponse(response));
  }

  const parsed = parseModeUpdateResponse(await readJson(response));
  if (!parsed.ok) {
    return failed({
      code: 'internal',
      message: i18n.t('common:role.switchError.unexpectedResponse'),
      hint: i18n.t('common:role.switchError.unexpectedResponseHint'),
    });
  }

  // Trust the server's echoed mode rather than our local request —
  // handles the rare race where the server normalizes the value.
  return { kind: 'ok', mode: parsed.value.mode, notSaved: parsed.value.notSaved ?? false };
}

export interface RoleContextValue {
  role: StemRole;
  setRole: (role: StemRole) => void;
  isSwitchingRole: boolean;
  roleSwitchError: RoleSwitchError | null;
  clearRoleSwitchError: () => void;
  /** The daemon took the last switch and could not save it: it holds until a restart. */
  roleNotSaved: boolean;
  /** The reflector's settings were saved, and this role with them. */
  markRoleSaved: (saved: StemRole) => void;
}

const RoleContext = createContext<RoleContextValue | null>(null);

interface RoleProviderProps {
  children: ReactNode;
}

export function RoleProvider({ children }: RoleProviderProps) {
  const [role, setRoleState] = useState<StemRole>(() => readPersistedRole());
  const [isSwitchingRole, setIsSwitchingRole] = useState<boolean>(false);
  const [roleSwitchError, setRoleSwitchError] = useState<RoleSwitchError | null>(null);
  const [roleNotSaved, setRoleNotSaved] = useState<boolean>(false);

  // Track the latest in-flight switch so an older response cannot
  // overwrite a newer one if the user clicks quickly.
  const inflightToken = useRef<number>(0);

  useEffect(() => {
    if (typeof window === 'undefined') {
      return;
    }
    window.localStorage.setItem(ROLE_STORAGE_KEY, role);
  }, [role]);

  // A switch started while this read is in flight wins over it.
  const isAuthenticated = useAuthStore((state) => state.isAuthenticated);
  useEffect(() => {
    if (!isAuthenticated) {
      return;
    }
    let current = true;
    const token = inflightToken.current;
    readDaemonRole()
      .then((daemonRole) => {
        if (current && daemonRole !== undefined && token === inflightToken.current) {
          setRoleState(daemonRole);
        }
      })
      .catch((error: unknown) => {
        logWarn('role-read-failed', {
          component: 'RoleContext',
          additionalData: { error: error instanceof Error ? error.message : 'request failed' },
        });
      });
    return () => {
      current = false;
    };
  }, [isAuthenticated]);

  const applySwitchResult = useCallback((result: SwitchResult, token: number): void => {
    if (token !== inflightToken.current) {
      return;
    }
    if (result.kind === 'ok') {
      setRoleState(result.mode);
      setRoleNotSaved(result.notSaved);
      setRoleSwitchError(null);
    } else if (result.kind === 'error') {
      setRoleSwitchError(result.error);
    }
    setIsSwitchingRole(false);
  }, []);

  const setRole = useCallback(
    (next: StemRole): void => {
      // Clear any previous error so the spinner replaces it visually
      // and the new attempt has a clean slate.
      setRoleSwitchError(null);
      setIsSwitchingRole(true);
      inflightToken.current += 1;
      const token = inflightToken.current;
      // Fire-and-forget — state updates happen inside applySwitchResult.
      // Using .then/.catch (instead of `void promise`) satisfies biome's
      // noVoid + noFloatingPromises rules together.
      requestModeSwitch(next)
        .then((result) => {
          applySwitchResult(result, token);
        })
        .catch((err: unknown) => {
          applySwitchResult(failed(toActionError(err)), token);
        });
    },
    [applySwitchResult],
  );

  const clearRoleSwitchError = useCallback((): void => {
    setRoleSwitchError(null);
  }, []);

  const markRoleSaved = useCallback(
    (saved: StemRole): void => {
      if (saved === role) setRoleNotSaved(false);
    },
    [role],
  );

  const value = useMemo<RoleContextValue>(
    () => ({
      role,
      setRole,
      isSwitchingRole,
      roleSwitchError,
      clearRoleSwitchError,
      roleNotSaved,
      markRoleSaved,
    }),
    [
      role,
      setRole,
      isSwitchingRole,
      roleSwitchError,
      clearRoleSwitchError,
      roleNotSaved,
      markRoleSaved,
    ],
  );

  return <RoleContext.Provider value={value}>{children}</RoleContext.Provider>;
}

export function useRole(): RoleContextValue {
  const ctx = useContext(RoleContext);
  if (!ctx) {
    throw new Error('useRole must be used inside <RoleProvider>');
  }
  return ctx;
}
