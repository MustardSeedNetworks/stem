/**
 * AppContext — shared state surface for the routed Stem pages.
 *
 * Stem App owns all the test/auth/state hooks; pages read from
 * this context to render their slice (Reflector view, Benchmark form,
 * etc.). This keeps state ownership in one place during the Phase A
 * router refactor — pages don't fetch anything themselves.
 */

import { createContext, type Dispatch, type SetStateAction, useContext } from 'react';
import type { PathCheckConfig } from '../components/PathCheckConfigForm';
import type { ProbeConfig } from '../components/ProbeConfigForm';
import type { RFC2544Config } from '../components/RFC2544ConfigForm';
import type { RFC2889Config } from '../components/RFC2889ConfigForm';
import type { RFC6349Config } from '../components/RFC6349ConfigForm';
import type { ReflectorProfile } from '../components/settings/types';
import type { TestProgress } from '../components/TestProgressBar';
import type { TrafficGenConfig } from '../components/TrafficGenConfigForm';
import type { TSNConfig } from '../components/TSNConfigForm';
import type { TwoWayConfig } from '../components/TwoWayConfigForm';
import type { Y1564Config } from '../components/Y1564ConfigForm';
import type { ApiError } from '../lib/apiError';
import type { StopOutcome } from '../stores/test-store';
import type { InterfaceInfo, Stats, TestResult } from '../types/api';

export interface AppContextValue {
  // Test configs
  rfc2544Config: RFC2544Config;
  setRFC2544Config: Dispatch<SetStateAction<RFC2544Config>>;
  rfc2889Config: RFC2889Config;
  setRFC2889Config: Dispatch<SetStateAction<RFC2889Config>>;
  pathCheckConfig: PathCheckConfig;
  setPathCheckConfig: Dispatch<SetStateAction<PathCheckConfig>>;
  rfc6349Config: RFC6349Config;
  setRFC6349Config: Dispatch<SetStateAction<RFC6349Config>>;
  twoWayConfig: TwoWayConfig;
  setTwoWayConfig: Dispatch<SetStateAction<TwoWayConfig>>;
  y1564Config: Y1564Config;
  setY1564Config: Dispatch<SetStateAction<Y1564Config>>;
  probeConfig: ProbeConfig;
  setProbeConfig: Dispatch<SetStateAction<ProbeConfig>>;
  tsnConfig: TSNConfig;
  setTSNConfig: Dispatch<SetStateAction<TSNConfig>>;
  trafficGenConfig: TrafficGenConfig;
  setTrafficGenConfig: Dispatch<SetStateAction<TrafficGenConfig>>;

  // Test selection state: one list across every module page.
  selectedTests: string[];
  toggleTest: (testId: string) => void;

  // Test result for History page
  testResult: TestResult | null;

  // Reflector-page surface (filled when the Reflector page mounts).
  interfaces: InterfaceInfo[];
  selectedInterface: string;
  setSelectedInterface: (name: string) => void;
  stats: Stats;
  reflectorProfile: ReflectorProfile;
  setReflectorProfile: Dispatch<SetStateAction<ReflectorProfile>>;
  /** Re-reads the interface list and status from the daemon. */
  onRefresh: () => void;
  onStartReflector: () => void;
  onStopReflector: () => void;
  isStartingReflector: boolean;
  reflectorStopOutcome: StopOutcome;
  reflectorStartError: ApiError | null;

  // Test-master run surface, read by <TestRunControls> under each test page's
  // header. It used to be passed down twenty props deep into the retired top
  // bar; the controls now sit on the page they run (UI-STEM-9).
  peer: string;
  setPeer: (peer: string) => void;
  peerPort: number;
  setPeerPort: (port: number) => void;
  /** Starts these tests: the selection the page's Run owns, never the whole list. */
  onStartTest: (tests: readonly string[]) => void;
  onStopTest: () => void;
  isStartingTest: boolean;
  stopOutcome: StopOutcome;
  testStartError: ApiError | null;
  testProgress: TestProgress;
}

export const AppContext = createContext<AppContextValue | null>(null);

export function useAppContext(): AppContextValue {
  const ctx = useContext(AppContext);
  if (!ctx) {
    throw new Error('useAppContext must be used inside <AppContext.Provider>');
  }
  return ctx;
}
