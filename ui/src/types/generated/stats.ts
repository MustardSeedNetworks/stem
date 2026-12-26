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
  waitingForLink?: boolean;
  noLinkSeconds?: number;
  elapsedSeconds?: number;
  estimatedRemainingSeconds: number | null;
  errorMessage?: string;
  errorHint?: string;
  failure?: Failure;
  reflectorPacketPath?: PacketPath;
}
export interface RunPlanStep {
  testType: string;
  module: string;
  status: 'pending' | 'running' | 'passed' | 'failed' | 'inconclusive' | 'notJudged' | 'skipped' | 'cancelled';
  config?: TestConfig;
  error?: string;
  failure?: Failure;
  hint?: string;
  unreachable?: boolean;
  result?: TestResultResponse;
}
export interface TestConfig {
  rfc2544?: RFC2544TestConfig;
  rfc2889?: RFC2889TestConfig;
  pathCheck?: PathCheckTestConfig;
  rfc6349?: RFC6349TestConfig;
  twoWay?: TwoWayTestConfig;
  y1564?: Y1564TestConfig;
  probe?: ProbeTestConfig;
  tsn?: TSNTestConfig;
  trafficGen?: TrafficGenTestConfig;
}
export interface RFC2544TestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  duration?: number;
  frameSizes?: number[];
  imix?: FrameMixEntry[];
  resolution?: number;
  maxLoss: number;
  warmup: number;
  trials?: number;
  stepSize?: number;
}
export interface FrameMixEntry {
  size: number;
  weight: number;
}
export interface RFC2889TestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  frameSize: number;
  duration?: number;
  warmup: number;
  acceptableLoss: number;
}
export interface PathCheckTestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  targetRateMbps?: number;
  minRTTMs: number;
  maxRTTMs?: number;
  rwndSize?: number;
  duration?: number;
  parallelStreams?: number;
  mss?: number;
}
export interface RFC6349TestConfig {
  bottleneckMbps: number;
  streams?: number;
  duration?: number;
  windowBytes: number;
  maxTransferTimeRatio: number;
  minEfficiencyPct: number;
  maxBufferDelayPct: number;
}
export interface TwoWayTestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  upMbps?: number;
  downMbps?: number;
  maxLossUpPct: number;
  maxLossDownPct: number;
  frameSize: number;
  duration?: number;
}
export interface Y1564TestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  cir?: number;
  eir?: number;
  policing?: boolean;
  cbs?: number;
  ebs?: number;
  frameSizes?: number[];
  emix?: FrameMixEntry[];
  configStepDuration?: number;
  perfTestDuration?: number;
  flrThreshold: number;
  fdThreshold?: number;
  fdvThreshold?: number;
}
export interface ProbeTestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  frameSize: number;
  count?: number;
  intervalMs?: number;
}
export interface TSNTestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  duration?: number;
  warmup: number;
  frameSize: number;
  maxLatencyNs?: number;
  maxMeanDeviationNs?: number;
  maxLossPct: number;
}
export interface TrafficGenTestConfig {
  vlanId?: number;
  vlanPriority?: number;
  vlanSource?: string;
  dscp?: number;
  frameSize: number;
  ratePct?: number;
  duration?: number;
  warmup: number;
  streamId: number;
}
export interface Failure {
  code: string;
  values?: {};
}
export interface TestResultResponse {
  status: string;
  testType?: string;
  module?: string;
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error' | 'notJudged';
  error?: string;
  message?: string;
  failure?: Failure;
  why?: Why;
  criteria?: Criteria;
  data?: unknown;
  vlan?: TagResult;
  dscp?: DSCPResult;
  suiteId?: string;
  steps?: RunPlanStep[];
  startedAt?: string;
  completedAt?: string;
  duration?: number;
  stemVersion?: string;
  stemCommit?: string;
  packetPath?: PacketPath;
  packetPathsDiffer?: boolean;
  linkSpeed?: Speed;
  linkFell?: boolean;
  farEndUnchecked?: boolean;
  deviceProven?: boolean;
}
export interface Why {
  code: string;
  values?: {};
  frameSize?: number;
  mix?: string;
}
export interface Criteria {
  [k: string]: number;
}
export interface TagResult {
  sent: Tag;
  compared: number;
  changed: number;
  cameBack?: Tag;
  cameBackInner?: Tag;
  limit: Mark;
}
export interface Tag {
  id: number;
  priority: number;
  service?: boolean;
}
export interface Mark {
  state: string;
  reason?: string;
}
export interface DSCPResult {
  sent: number;
  compared: number;
  changed: number;
  cameBack?: DSCPCount[];
  limit: Mark;
}
export interface DSCPCount {
  value: number;
  frames: number;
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
        | 'library_missing'
        | 'vlan_stripping'
        | 'vlan_file_unreadable'
        | 'setup_failed'
      )
    | null;
  detail: string;
  notPromiscuous?: boolean;
  otherAddress?: string;
}
export interface Speed {
  mbps: number;
  source: 'reported' | 'virtual' | 'entered';
  limit?: 'halfDuplex' | 'bondMember';
  tagBytes?: number;
  portMbps?: number;
}
