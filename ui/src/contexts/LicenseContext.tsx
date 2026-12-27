/**
 * LicenseContext — the active licence, read in one place and shared.
 *
 * Stem knew its entitlement in exactly one place: the licence panel inside the
 * settings drawer, which fetched `/api/v1/license` for itself. So a Pro-gated
 * module could not tell an operator it was gated until the run came back 402
 * (UI-STEM-15). The status is fetched here, on load, when the window
 * gets focus, hourly, when a mark of the license's end passes and when a test
 * is refused, so a page left open sees its license end.
 *
 * The shape is the generated wire type, not a hand-written copy: the panel's
 * own copy was missing `platform`, `licenseKey` and `message` and made
 * `expiresAt` required where the DTO omits a zero time. A hand-typed DTO is
 * compared to nothing, which is how seed's gates read `undefined` for a
 * release (seed#2688).
 */

import type { ActionErrorValue } from '@mustardseednetworks/ui-shared/ActionError';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from 'react';
import type { LicenseFeature } from '../lib/licenseReason';
import { authFetch } from '../stores/auth-store';
import type { LicenseStatus } from '../types/generated/license-status';
import { logWarn } from '../utils/logger';

export const LICENSE_ENDPOINT = '/api/v1/license';

const REFRESH_MS = 60 * 60 * 1000;

/** Days before the end at which the daemon's answer changes. */
const MARKS = [30, 7, 0];

/** How long until the next mark has passed; Infinity without one. */
function untilNextMark(expiresAt: string | undefined): number {
  if (!expiresAt) {
    return Number.POSITIVE_INFINITY;
  }
  const end = Date.parse(expiresAt);
  const ahead = MARKS.map((days) => end - days * 24 * REFRESH_MS - Date.now()).filter(
    (wait) => wait > 0,
  );
  // A second later, so that the daemon is past it too.
  return Math.min(...ahead) + 1000;
}

interface LicenseContextValue {
  status: LicenseStatus | null;
  /** True until the first fetch settles, however it settles. */
  loading: boolean;
  refresh: () => Promise<void>;
  /** True iff the active licence grants the feature. */
  hasFeature: (feature: LicenseFeature) => boolean;
}

const LicenseContext = createContext<LicenseContextValue | null>(null);

interface LicenseProviderProps {
  children: ReactNode;
  /** Why the last test did not start: it can be the first sign that the license ended. */
  startError?: ActionErrorValue | null;
}

export function LicenseProvider({
  children,
  startError,
}: LicenseProviderProps): React.ReactElement {
  const [status, setStatus] = useState<LicenseStatus | null>(null);
  const [loading, setLoading] = useState(true);

  const asked = useRef(0);

  const refresh = useCallback(async (): Promise<void> => {
    asked.current += 1;
    const turn = asked.current;
    try {
      const response = await authFetch(LICENSE_ENDPOINT);
      if (response.ok) {
        const answer = (await response.json()) as LicenseStatus;
        // An older answer that arrives late does not replace a newer one.
        if (turn === asked.current) {
          setStatus(answer);
        }
      }
    } catch (error) {
      // An unreachable daemon is not an entitlement: leave the last known
      // status alone and let the gate treat unknown as ungated, so a network
      // blip cannot put a paying operator behind a pitch. The License
      // settings section shows the reason when the operator opens it.
      logWarn('license-status-unavailable', {
        component: 'LicenseContext',
        additionalData: { error: error instanceof Error ? error.message : 'request failed' },
      });
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    const update = (): void => void refresh();
    update();
    window.addEventListener('focus', update);
    const timer = window.setInterval(update, REFRESH_MS);
    return (): void => {
      window.removeEventListener('focus', update);
      window.clearInterval(timer);
    };
  }, [refresh]);

  useEffect(() => {
    if (startError) {
      void refresh();
    }
  }, [startError, refresh]);

  // A mark further away than the hourly refresh is planned after a later one:
  // setTimeout cannot wait for more than 24 days.
  useEffect(() => {
    const wait = untilNextMark(status?.expiresAt);
    if (wait > REFRESH_MS + 1000) {
      return;
    }
    const timer = window.setTimeout(() => void refresh(), wait);
    return (): void => window.clearTimeout(timer);
  }, [status, refresh]);

  const hasFeature = useCallback(
    (feature: LicenseFeature): boolean => status?.features?.includes(feature) === true,
    [status],
  );

  return (
    <LicenseContext.Provider value={{ status, loading, refresh, hasFeature }}>
      {children}
    </LicenseContext.Provider>
  );
}

export function useLicense(): LicenseContextValue {
  const ctx = useContext(LicenseContext);
  if (!ctx) {
    throw new Error('useLicense() must be called inside <LicenseProvider>');
  }
  return ctx;
}
