/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * Stats — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface Stats {
  packetsReceived: number;
  packetsSent: number;
  bytesReceived: number;
  bytesSent: number;
  currentPps: number;
  currentMbps: number;
  uptime: number;
  testStatus: 'idle' | 'starting' | 'running' | 'completed' | 'error' | 'stopped' | 'cancelled';
  currentTest: string | null;
  suiteId?: string;
  steps?: RunPlanStep[];
  currentStep?: number;
  stepsComplete?: number;
  stepsTotal?: number;
  phase?: string;
  elapsedSeconds?: number;
  estimatedRemainingSeconds: number | null;
  errorMessage?: string;
  errorHint?: string;
  reflectorPacketPath?: PacketPath;
}
export interface RunPlanStep {
  testType: string;
  module: string;
  status: 'pending' | 'running' | 'passed' | 'failed' | 'inconclusive' | 'skipped' | 'cancelled';
  config?: TestConfig;
  error?: string;
  result?: TestResultResponse;
}
export interface TestConfig {
  rfc2544?: RFC2544TestConfig;
  rfc2889?: RFC2889TestConfig;
  rfc6349?: RFC6349TestConfig;
  y1564?: Y1564TestConfig;
  y1731?: Y1731TestConfig;
  tsn?: TSNTestConfig;
  trafficGen?: TrafficGenTestConfig;
}
export interface RFC2544TestConfig {
  duration: number;
  frameSizes: number[];
  imix?: FrameMixEntry[];
  resolution: number;
  maxLoss: number;
  warmup: number;
  trials: number;
  stepSize: number;
  bidirectional: boolean;
}
export interface FrameMixEntry {
  size: number;
  weight: number;
}
export interface RFC2889TestConfig {
  frameSize: number;
  duration: number;
  warmup: number;
  addressCount: number;
  acceptableLoss: number;
  portCount: number;
  pattern: number;
}
export interface RFC6349TestConfig {
  targetRateMbps: number;
  minRTTMs: number;
  maxRTTMs: number;
  rwndSize: number;
  duration: number;
  parallelStreams: number;
  mss: number;
  mode: number;
}
export interface Y1564TestConfig {
  cir: number;
  eir: number;
  cbs: number;
  ebs: number;
  frameSizes: number[];
  emix?: FrameMixEntry[];
  configStepDuration: number;
  perfTestDuration: number;
  flrThreshold: number;
  fdThreshold: number;
  fdvThreshold: number;
}
export interface Y1731TestConfig {
  mepId: number;
  megLevel: number;
  megId: string;
  ccmInterval: number;
  priority: number;
  duration: number;
  intervalMs: number;
  count: number;
  frameSize: number;
  priorityTagged: boolean;
}
export interface TSNTestConfig {
  duration: number;
  warmup: number;
  frameSize: number;
  maxLatencyNs: number;
  maxJitterNs: number;
  requirePTPSync: boolean;
  maxSyncOffsetNs: number;
  ptpEnabled: boolean;
  preemptionEnabled: boolean;
  numTrafficClasses: number;
  baseTimeNs: number;
  cycleTimeNs: number;
  trafficClass: number;
}
export interface TrafficGenTestConfig {
  frameSize: number;
  ratePct: number;
  duration: number;
  warmup: number;
  streamId: number;
}
export interface TestResultResponse {
  status: string;
  testType?: string;
  module?: string;
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error';
  error?: string;
  message?: string;
  criteria?: Criteria;
  data?: unknown;
  suiteId?: string;
  steps?: RunPlanStep[];
  startedAt?: string;
  completedAt?: string;
  duration?: number;
  stemVersion?: string;
  stemCommit?: string;
  packetPath?: PacketPath;
}
export interface Criteria {
  [k: string]: number;
}
export interface PacketPath {
  path: 'xdp' | 'af_packet' | 'none';
  xdpAttach: ('native' | 'generic') | null;
  zeroCopy: boolean;
  inKernelReflect: boolean;
  queues: number;
  realtime: boolean;
  fallbackReason:
    | (
        | 'unprivileged_container'
        | 'missing_capability'
        | 'kernel_too_old'
        | 'driver_rejected'
        | 'interface_busy'
        | 'memlock_limit'
        | 'not_built'
        | 'jumbo_mtu'
      )
    | null;
  detail: string;
}
