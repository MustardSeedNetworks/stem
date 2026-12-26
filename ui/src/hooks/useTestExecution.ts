/**
 * @fileoverview useTestExecution — test/interface/stats orchestration hook.
 * @description Owns the interfaces + stats React Query reads, the connection
 *              indicator, the test start/stop handlers, and the test-status
 *              state machine that fetches a result on completion. Extracted
 *              verbatim from App.tsx during the W5.5 providers+routing
 *              decomposition — behavior is unchanged.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license BUSL-1.1
 */

import { useQuery } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { PathCheckConfig } from '../components/PathCheckConfigForm';
import type { ProbeConfig } from '../components/ProbeConfigForm';
import type { RFC2544Config } from '../components/RFC2544ConfigForm';
import type { RFC2889Config } from '../components/RFC2889ConfigForm';
import type { RFC6349Config } from '../components/RFC6349ConfigForm';
import { useTestProgress } from '../components/TestProgressBar';
import type { TrafficGenConfig } from '../components/TrafficGenConfigForm';
import type { TSNConfig } from '../components/TSNConfigForm';
import type { TwoWayConfig } from '../components/TwoWayConfigForm';
import type { Y1564Config } from '../components/Y1564ConfigForm';
import { useRole } from '../contexts/RoleContext';
import { usedSettings } from '../forms/testSettings';
import { type ApiError, failureFromResponse, toActionError } from '../lib/apiError';
import { authFetch, useAuthStore } from '../stores/auth-store';
import { dscpSettings, useDscpStore } from '../stores/dscp-store';
import { type StopOutcome, useTestStore } from '../stores/test-store';
import { useVlanStore, type VlanFields, vlanSettings } from '../stores/vlan-store';
import {
  type InterfaceInfo,
  initialStats,
  isValidInterfaceArray,
  isValidStats,
  type Stats,
  type TestResult,
} from '../types/api';
import { logError, logWarn } from '../utils/logger';

/**
 * Statuses that mean the run is over, whatever ended it. One list, because the
 * transition detector and the result filter drifting apart is how a stopped
 * run lost its result: the daemon reports "stopped" for a stopped reflector
 * (internal/api/types.go statusStopped), as terminal as "completed" (#1248).
 */
export function isTerminalTestStatus(status: string): boolean {
  return (
    status === 'completed' || status === 'error' || status === 'cancelled' || status === 'stopped'
  );
}

// Helper: check if test just reached a terminal status
function isTestCompleted(prev: string, curr: string): boolean {
  return isTerminalTestStatus(curr) && prev !== curr;
}

// Helper: check if new test is starting
function isTestStarting(prev: string, curr: string): boolean {
  return curr === 'starting' && prev !== 'starting';
}

/**
 * Map the daemon's testStatus onto the union the UI renders. An unrecognised
 * status falls back to 'idle', so one the daemon really sends and this switch
 * omits reads as "nothing is happening" (#1248). Exported for test.
 */
export function normalizeTestStatus(status?: string): Stats['testStatus'] {
  switch (status) {
    case 'starting':
      return 'starting';
    case 'running':
      return 'running';
    case 'completed':
      return 'completed';
    case 'cancelled':
      return 'cancelled';
    case 'stopped':
      return 'stopped';
    case 'error':
      return 'error';
    default:
      return 'idle';
  }
}

function mapStatsPayload(payload: Partial<Stats>): Stats {
  return {
    packetsReceived: Number(payload.packetsReceived ?? 0),
    packetsSent: Number(payload.packetsSent ?? 0),
    bytesReceived: Number(payload.bytesReceived ?? 0),
    bytesSent: Number(payload.bytesSent ?? 0),
    currentPps: Number(payload.currentPps ?? 0),
    currentMbps: Number(payload.currentMbps ?? 0),
    uptime: Number(payload.uptime ?? 0),
    testStatus: normalizeTestStatus(payload.testStatus),
    currentTest: payload.currentTest ?? null,
    errorMessage: payload.errorMessage,
    errorHint: payload.errorHint,
    failure: payload.failure,
    suiteId: payload.suiteId ?? '',
    steps: payload.steps ?? [],
    currentStep: Number(payload.currentStep ?? 0),
    stepsComplete: Number(payload.stepsComplete ?? 0),
    stepsTotal: Number(payload.stepsTotal ?? 0),
    phase: payload.phase ?? '',
    waitingForLink: payload.waitingForLink ?? false,
    noLinkSeconds: payload.noLinkSeconds ?? 0,
    elapsedSeconds: Number(payload.elapsedSeconds ?? 0),
    estimatedRemainingSeconds: payload.estimatedRemainingSeconds ?? null,
    reflectorPacketPath: payload.reflectorPacketPath,
  };
}

function unavailableResult(message: string): TestResult {
  return {
    status: 'error',
    verdict: 'error',
    error: message,
  };
}

export async function resolveTestResult(
  response: Response,
  { errorMessage, failure }: Pick<Stats, 'errorMessage' | 'failure'> = {},
): Promise<TestResult | null> {
  if (!response.ok) {
    return unavailableResult(`Result unavailable (HTTP ${response.status})`);
  }
  const result = await (response.json() as Promise<TestResult>);
  // The endpoint answers mid-run too; only a finished run is a result to pin.
  // Decided here, beside the terminal-status list, rather than at the call
  // site — the two drifting apart is what lost a stopped run its result.
  if (!isTerminalTestStatus(result.status)) {
    return null;
  }
  if (errorMessage && !result.error) {
    return {
      ...result,
      verdict: result.verdict === 'fail' ? 'fail' : 'error',
      error: errorMessage,
      failure,
    };
  }
  return result;
}

/**
 * Resolve a stop response into the outcome the UI renders.
 *
 * A stop the daemon refuses — "No test is currently running" — is an answer,
 * not an error: it is reported to the operator, not logged and dropped
 * (#1080).
 */
export async function resolveStopOutcome(response: Response): Promise<StopOutcome> {
  if (response.ok) {
    return { kind: 'stopped' };
  }
  return { kind: 'stopRejected', error: await failureFromResponse(response) };
}

/**
 * Build test configuration based on test type prefix.
 *
 * Exported for test: this is the mapping that decides which config block the
 * daemon receives, so a wrong entry silently measures something other than
 * what the operator selected.
 */
export function buildTestConfig(
  testType: string,
  configs: {
    rfc2544: RFC2544Config;
    rfc2889: RFC2889Config;
    pathCheck: PathCheckConfig;
    rfc6349: RFC6349Config;
    twoWay: TwoWayConfig;
    y1564: Y1564Config;
    probe: ProbeConfig;
    tsn: TSNConfig;
    trafficGen: TrafficGenConfig;
    vlan?: VlanFields;
    dscp?: string;
  },
): Record<string, unknown> | undefined {
  // By prefix: the name of the config block and what the operator set in it.
  const blocks: Record<string, [string, object]> = {
    rfc2544: ['rfc2544', configs.rfc2544],
    rfc2889: ['rfc2889', configs.rfc2889],
    pathcheck: ['pathCheck', configs.pathCheck],
    rfc6349: ['rfc6349', configs.rfc6349],
    two_way: ['twoWay', configs.twoWay],
    y1564: ['y1564', configs.y1564],
    // MEF 48/49 service activation is configured by the Y.1564 form.
    mef: ['y1564', configs.y1564],
    udp_probe: ['probe', configs.probe],
    tsn: ['tsn', configs.tsn],
    custom_stream: ['trafficGen', configs.trafficGen],
  };

  for (const [prefix, [name, config]] of Object.entries(blocks)) {
    if (testType.startsWith(prefix)) {
      const marks = {
        ...(configs.vlan ? vlanSettings(configs.vlan) : {}),
        ...dscpSettings(configs.dscp ?? ''),
      };
      return { [name]: usedSettings(testType, { ...config, ...marks }) };
    }
  }

  return;
}

export interface UseTestExecution {
  connected: boolean;
  interfaces: InterfaceInfo[];
  selectedInterface: string;
  setSelectedInterface: (name: string) => void;
  peer: string;
  setPeer: (peer: string) => void;
  peerPort: number;
  setPeerPort: (port: number) => void;
  stats: Stats;
  testResult: TestResult | null;
  testProgress: ReturnType<typeof useTestProgress>;
  isStartingTest: boolean;
  stopOutcome: StopOutcome;
  testStartError: ApiError | null;
  /**
   * Start a run of exactly `testTypes`. Every caller names what it runs: a
   * module page its own ticked tests, the Reflector page `['reflect']`.
   */
  handleStartTest: (testTypes: readonly string[]) => Promise<void>;
  handleStopTest: () => Promise<void>;
  refetchInterfaces: () => void;
}

/** How often a disconnected page asks for the interface list again. */
const RECONNECT_MS = 2000;

/**
 * Orchestrates test execution and the live interface/stats reads for the
 * Stem shell. State that the routed pages consume is surfaced through the
 * returned object (and threaded into AppContext by the caller).
 */
export function useTestExecution(): UseTestExecution {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  // The role is the run mode. RoleContext persists the choice to localStorage,
  // and the header's RoleChip and each page's RoleGuard change it.
  const { role: mode } = useRole();
  // Test-execution config + run state lives in the test-store. Its setters are
  // useState-compatible (accept a value or an updater).
  const {
    reflectorProfile,
    isStartingTest,
    setIsStartingTest,
    stopOutcome,
    setStopOutcome,
    testStartError,
    setTestStartError,
    rfc2544Config,
    rfc2889Config,
    pathCheckConfig,
    rfc6349Config,
    twoWayConfig,
    y1564Config,
    probeConfig,
    tsnConfig,
    trafficGenConfig,
  } = useTestStore();

  // `connected` (interfaces reachable) is App-local: seeded from the persisted
  // auth flag to avoid a "Disconnected" flash on reload, then reconciled off
  // the interfaces query (success → true) and the auth flag (signed out → false).
  const [connected, setConnected] = useState<boolean>(
    () => useAuthStore.getState().isAuthenticated,
  );
  const [testResult, setTestResult] = useState<TestResult | null>(null);
  const [selectedInterface, setSelectedInterface] = useState<string>('');
  const [peer, setPeer] = useState<string>('');
  const [peerPort, setPeerPort] = useState<number>(3842);

  // Preselect the best-scoring approved interface, keeping any choice already
  // made. An unapproved one is never preselected: the operator has to choose
  // it, and choosing it is what opens the approval prompt (D-STEM-95).
  const selectBestInterface = useCallback((interfaceData: InterfaceInfo[]): void => {
    const approved = interfaceData.filter((iface) => iface.approved);
    if (approved.length === 0) {
      return;
    }
    setSelectedInterface((prev) => {
      if (prev) {
        return prev;
      }
      return approved.reduce((a, b) => (a.score > b.score ? a : b)).name;
    });
  }, []);

  // Interfaces are a React Query read. Connection + best-interface selection
  // are driven off the query result below (see the interface effects). One
  // failure shows as disconnected at once (no retry), and the list is then read
  // again until it loads: the stats poll is off meanwhile, so nothing else
  // would notice the daemon coming back (#2563).
  const {
    data: interfacesData,
    dataUpdatedAt: interfacesUpdatedAt,
    refetch: refetchInterfaces,
    error: interfacesError,
  } = useQuery<InterfaceInfo[]>({
    queryKey: ['interfaces'],
    enabled: isAuthenticated,
    retry: false,
    refetchInterval: ({ state }): number | false =>
      state.status === 'error' ? RECONNECT_MS : false,
    refetchIntervalInBackground: true,
    queryFn: async ({ signal }): Promise<InterfaceInfo[]> => {
      const response = await authFetch('/api/v1/interfaces', { signal });
      if (!response.ok) {
        throw new Error('Failed to load interfaces');
      }
      const data = await (response.json() as Promise<unknown>);
      if (!isValidInterfaceArray(data)) {
        throw new Error('Invalid interface data received from server');
      }
      return data;
    },
  });
  const interfaces = interfacesData ?? [];

  // Fetch test result when test completes
  const fetchTestResult = useCallback(async (ended: Partial<Stats>) => {
    try {
      const response = await authFetch('/api/v1/test/result');
      const data = await resolveTestResult(response, ended);
      if (data) {
        setTestResult(data);
      }
    } catch (error) {
      // Log for debugging but don't disrupt UX for result fetching
      logWarn('Failed to fetch test result', {
        component: 'App',
        action: 'fetchTestResult',
        additionalData: {
          error: error instanceof Error ? error.message : String(error),
        },
      });
      setTestResult(
        unavailableResult(
          error instanceof Error
            ? `Result unavailable: ${error.message}`
            : 'Result unavailable: request failed',
        ),
      );
    }
  }, []);

  // Track previous test status to detect transitions
  const prevTestStatus = useRef<string>('idle');

  // Handle test status transitions - extracted to reduce cognitive complexity
  const handleStatusTransition = useCallback(
    (prevStatus: string, newStatus: string, ended: Partial<Stats>): void => {
      if (isTestCompleted(prevStatus, newStatus)) {
        void fetchTestResult(ended);
      }
      if (isTestStarting(prevStatus, newStatus)) {
        setTestResult(null);
      }
      prevTestStatus.current = newStatus;
    },
    [fetchTestResult],
  );

  // Stats are polled via React Query while connected (1s interval, in the
  // background too — matching the previous setInterval). retry:false +
  // staleTime:0 keep the cadence single-shot-per-tick and always fresh; the
  // status-transition side-effect runs off the data below.
  const { data: statsData } = useQuery({
    queryKey: ['stats'],
    enabled: connected,
    refetchInterval: 1000,
    refetchIntervalInBackground: true,
    staleTime: 0,
    retry: false,
    queryFn: async ({ signal }): Promise<Stats> => {
      const response = await authFetch('/api/v1/stats', { signal });
      if (!response.ok) {
        throw new Error('Failed to refresh stats');
      }
      const data = await (response.json() as Promise<unknown>);
      if (!isValidStats(data)) {
        throw new Error('Invalid stats data received from server');
      }
      return mapStatsPayload(data as Partial<Stats>);
    },
  });
  const stats = statsData ?? initialStats;

  const testProgress = useTestProgress(stats);

  const handleStartTest = useCallback(
    async (testTypes: readonly string[]): Promise<void> => {
      if (!isAuthenticated) {
        return;
      }
      setIsStartingTest(true);
      setTestStartError(null);
      setStopOutcome({ kind: 'idle' });

      try {
        const configs = {
          rfc2544: rfc2544Config,
          rfc2889: rfc2889Config,
          pathCheck: pathCheckConfig,
          rfc6349: rfc6349Config,
          twoWay: twoWayConfig,
          y1564: y1564Config,
          probe: probeConfig,
          tsn: tsnConfig,
          trafficGen: trafficGenConfig,
          vlan: useVlanStore.getState(),
          dscp: useDscpStore.getState().value,
        };
        const tests = testTypes.map((testType) => ({
          testType,
          config: buildTestConfig(testType, configs),
        }));

        const response = await authFetch('/api/v1/test/start', {
          method: 'POST',
          body: JSON.stringify({
            interface: selectedInterface,
            peer: mode === 'test_master' ? peer.trim() : undefined,
            peerPort: mode === 'test_master' ? peerPort : undefined,
            profile: tests.some((step) => step.testType === 'reflect')
              ? reflectorProfile
              : undefined,
            tests,
          }),
        });

        if (!response.ok) {
          setTestStartError(await failureFromResponse(response));
          return;
        }

        // Status updates will come from polling - don't update optimistically
      } catch (error) {
        setTestStartError(toActionError(error));
      } finally {
        setIsStartingTest(false);
      }
    },
    [
      mode,
      peer,
      peerPort,
      reflectorProfile,
      isAuthenticated,
      rfc2544Config,
      rfc2889Config,
      pathCheckConfig,
      rfc6349Config,
      twoWayConfig,
      selectedInterface,
      trafficGenConfig,
      tsnConfig,
      y1564Config,
      probeConfig,
      setIsStartingTest,
      setTestStartError,
      setStopOutcome,
    ],
  );

  const handleStopTest = useCallback(async (): Promise<void> => {
    if (!isAuthenticated) {
      return;
    }
    setStopOutcome({ kind: 'stopping' });
    try {
      const response = await authFetch('/api/v1/test/stop', { method: 'POST' });
      setStopOutcome(await resolveStopOutcome(response));
    } catch (error) {
      // The request never reached the daemon; a refusal is not this branch.
      logError(error, {
        component: 'App',
        action: 'handleStopTest',
      });
      setStopOutcome({ kind: 'stopFailed', error: toActionError(error) });
    }
  }, [isAuthenticated, setStopOutcome]);

  // A failed start stays beside the control until the operator changes what
  // they asked it to run, so these setters also drop it.
  const chooseInterface = useCallback(
    (name: string): void => {
      setSelectedInterface(name);
      setTestStartError(null);
    },
    [setTestStartError],
  );
  const choosePeer = useCallback(
    (next: string): void => {
      setPeer(next);
      setTestStartError(null);
    },
    [setTestStartError],
  );
  const choosePeerPort = useCallback(
    (next: number): void => {
      setPeerPort(next);
      setTestStartError(null);
    },
    [setTestStartError],
  );

  // Signing out (store flips isAuthenticated false on logout/expiry) drops the
  // connection indicator; the interfaces query owns the reconnect (→ true) side.
  useEffect(() => {
    if (!isAuthenticated) {
      setConnected(false);
    }
  }, [isAuthenticated]);

  // Drive interface auto-selection + connection state off the interfaces query.
  // (The query itself fetches on mount and whenever isAuthenticated flips true.)
  useEffect(() => {
    if (interfacesData) {
      selectBestInterface(interfacesData);
    }
  }, [interfacesData, selectBestInterface]);

  // Off the read's time, not its data: a list that comes back unchanged after a
  // failure is the same object, and still means the daemon is answering.
  useEffect(() => {
    if (interfacesUpdatedAt > 0) {
      setConnected(true);
    }
  }, [interfacesUpdatedAt]);

  // A genuine load failure drops the connection; an auth lapse does not (the
  // auth flow owns that transition), matching the previous fetch's behavior.
  useEffect(() => {
    if (interfacesError && toActionError(interfacesError).code !== 'unauthenticated') {
      setConnected(false);
    }
  }, [interfacesError]);

  // Each new stats payload drives the test-status state machine (detect
  // start/complete transitions, fetch the result on completion). The polling
  // itself is owned by the stats query's refetchInterval above.
  useEffect(() => {
    if (statsData) {
      handleStatusTransition(prevTestStatus.current, statsData.testStatus, statsData);
    }
  }, [statsData, handleStatusTransition]);

  return {
    connected,
    interfaces,
    selectedInterface,
    setSelectedInterface: chooseInterface,
    peer,
    setPeer: choosePeer,
    peerPort,
    setPeerPort: choosePeerPort,
    stats,
    testResult,
    testProgress,
    isStartingTest,
    stopOutcome,
    testStartError,
    handleStartTest,
    handleStopTest,
    refetchInterfaces: () => {
      refetchInterfaces().catch((error: unknown) => {
        // Connection state is reconciled by the interface effects.
        logWarn('Interface refresh failed', {
          component: 'useTestExecution',
          additionalData: { error: toActionError(error).message },
        });
      });
    },
  };
}
