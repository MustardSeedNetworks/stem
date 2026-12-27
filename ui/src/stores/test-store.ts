/**
 * Test Store
 *
 * Zustand store for the test-execution configuration and run state that
 * previously lived as local `useState` in App.tsx (stage 4 of the App.tsx
 * decomposition): the selected tests, reflector profile, per-protocol config
 * objects, and the start/stop/error flags.
 *
 * Every setter mirrors React's `useState` dispatch — it accepts either a value
 * or an updater `(prev) => next` — so call sites (the config forms, the
 * selected-tests toggles) are exact drop-ins and behaviour is preserved.
 *
 * Not persisted: matches the previous useState behaviour (test config resets on
 * reload).
 */

import { create } from 'zustand';
import { devtools } from 'zustand/middleware';
import { defaultPathCheckConfig, type PathCheckConfig } from '../components/PathCheckConfigForm';
import { defaultProbeConfig, type ProbeConfig } from '../components/ProbeConfigForm';
import { defaultRFC2544Config, type RFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultRFC2889Config, type RFC2889Config } from '../components/RFC2889ConfigForm';
import { defaultRFC6349Config, type RFC6349Config } from '../components/RFC6349ConfigForm';
import type { ReflectorProfile } from '../components/settings/types';
import { defaultTrafficGenConfig, type TrafficGenConfig } from '../components/TrafficGenConfigForm';
import { defaultTSNConfig, type TSNConfig } from '../components/TSNConfigForm';
import { defaultTwoWayConfig, type TwoWayConfig } from '../components/TwoWayConfigForm';
import { defaultY1564Config, type Y1564Config } from '../components/Y1564ConfigForm';
import type { ApiError } from '../lib/apiError';

/**
 * What happened to the last stop request.
 *
 * `handleStopTest` used to keep a boolean and swallow every non-2xx answer, so
 * a refused stop looked identical to a successful one (#1080). The daemon's
 * refusal is carried here and rendered.
 */
export type StopOutcome =
  | { kind: 'idle' }
  | { kind: 'stopping' }
  | { kind: 'stopped' }
  | { kind: 'stopRejected'; error: ApiError }
  | { kind: 'stopFailed'; error: ApiError };

/** React-useState-style update: a value or an updater function. */
type SetState<T> = T | ((prev: T) => T);

function resolve<T>(update: SetState<T>, prev: T): T {
  return typeof update === 'function' ? (update as (p: T) => T)(prev) : update;
}

interface TestState {
  selectedTests: string[];
  reflectorProfile: ReflectorProfile;
  isStartingTest: boolean;
  stopOutcome: StopOutcome;
  testStartError: ApiError | null;
  rfc2544Config: RFC2544Config;
  rfc2889Config: RFC2889Config;
  pathCheckConfig: PathCheckConfig;
  rfc6349Config: RFC6349Config;
  twoWayConfig: TwoWayConfig;
  y1564Config: Y1564Config;
  probeConfig: ProbeConfig;
  tsnConfig: TSNConfig;
  trafficGenConfig: TrafficGenConfig;
}

interface TestActions {
  setSelectedTests: (update: SetState<string[]>) => void;
  /** Ticks a test, or unticks it when it is already selected. */
  toggleTest: (testId: string) => void;
  setReflectorProfile: (update: SetState<ReflectorProfile>) => void;
  setIsStartingTest: (update: SetState<boolean>) => void;
  setStopOutcome: (update: SetState<StopOutcome>) => void;
  setTestStartError: (update: SetState<ApiError | null>) => void;
  setRFC2544Config: (update: SetState<RFC2544Config>) => void;
  setRFC2889Config: (update: SetState<RFC2889Config>) => void;
  setPathCheckConfig: (update: SetState<PathCheckConfig>) => void;
  setRFC6349Config: (update: SetState<RFC6349Config>) => void;
  setTwoWayConfig: (update: SetState<TwoWayConfig>) => void;
  setY1564Config: (update: SetState<Y1564Config>) => void;
  setProbeConfig: (update: SetState<ProbeConfig>) => void;
  setTSNConfig: (update: SetState<TSNConfig>) => void;
  setTrafficGenConfig: (update: SetState<TrafficGenConfig>) => void;
}

export type TestStore = TestState & TestActions;

export const useTestStore = create<TestStore>()(
  devtools(
    (set) => ({
      selectedTests: [
        'rfc2544_throughput',
        'rfc2544_latency',
        'rfc2544_frame_loss',
        'rfc2544_back_to_back',
      ],
      reflectorProfile: 'all',
      isStartingTest: false,
      stopOutcome: { kind: 'idle' },
      testStartError: null,
      rfc2544Config: defaultRFC2544Config,
      rfc2889Config: defaultRFC2889Config,
      pathCheckConfig: defaultPathCheckConfig,
      rfc6349Config: defaultRFC6349Config,
      twoWayConfig: defaultTwoWayConfig,
      y1564Config: defaultY1564Config,
      probeConfig: defaultProbeConfig,
      tsnConfig: defaultTSNConfig,
      trafficGenConfig: defaultTrafficGenConfig,
      setSelectedTests: (u) =>
        set((s) => ({ selectedTests: resolve(u, s.selectedTests) }), false, 'setSelectedTests'),
      toggleTest: (testId) =>
        set(
          (s) => ({
            selectedTests: s.selectedTests.includes(testId)
              ? s.selectedTests.filter((id) => id !== testId)
              : [...s.selectedTests, testId],
          }),
          false,
          'toggleTest',
        ),
      setReflectorProfile: (u) =>
        set(
          (s) => ({ reflectorProfile: resolve(u, s.reflectorProfile) }),
          false,
          'setReflectorProfile',
        ),
      setIsStartingTest: (u) =>
        set((s) => ({ isStartingTest: resolve(u, s.isStartingTest) }), false, 'setIsStartingTest'),
      setStopOutcome: (u) =>
        set((s) => ({ stopOutcome: resolve(u, s.stopOutcome) }), false, 'setStopOutcome'),
      setTestStartError: (u) =>
        set((s) => ({ testStartError: resolve(u, s.testStartError) }), false, 'setTestStartError'),
      setRFC2544Config: (u) =>
        set((s) => ({ rfc2544Config: resolve(u, s.rfc2544Config) }), false, 'setRFC2544Config'),
      setRFC2889Config: (u) =>
        set((s) => ({ rfc2889Config: resolve(u, s.rfc2889Config) }), false, 'setRFC2889Config'),
      setRFC6349Config: (u) =>
        set((s) => ({ rfc6349Config: resolve(u, s.rfc6349Config) }), false, 'setRFC6349Config'),
      setTwoWayConfig: (u) =>
        set((s) => ({ twoWayConfig: resolve(u, s.twoWayConfig) }), false, 'setTwoWayConfig'),
      setPathCheckConfig: (u) =>
        set(
          (s) => ({ pathCheckConfig: resolve(u, s.pathCheckConfig) }),
          false,
          'setPathCheckConfig',
        ),
      setY1564Config: (u) =>
        set((s) => ({ y1564Config: resolve(u, s.y1564Config) }), false, 'setY1564Config'),
      setProbeConfig: (u) =>
        set((s) => ({ probeConfig: resolve(u, s.probeConfig) }), false, 'setProbeConfig'),
      setTSNConfig: (u) =>
        set((s) => ({ tsnConfig: resolve(u, s.tsnConfig) }), false, 'setTSNConfig'),
      setTrafficGenConfig: (u) =>
        set(
          (s) => ({ trafficGenConfig: resolve(u, s.trafficGenConfig) }),
          false,
          'setTrafficGenConfig',
        ),
    }),
    { name: 'test-store' },
  ),
);
