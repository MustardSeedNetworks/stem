/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * Campaign — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface Campaign {
  reason?: string;
  failure?: Failure;
  why?: Why;
  id: string;
  status: 'scheduled' | 'missed' | 'running' | 'completed' | 'cancelled' | 'interrupted';
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error';
  startAt: string;
  startedAt?: string;
  endedAt?: string;
  interface: string;
  deviceCount: number;
  startedBy?: string;
  apiToken?: string;
  apiTokenId?: string;
  stemVersion: string;
  stemCommit: string;
  tests: unknown[];
  devices: DeviceResult[];
  noLinkSeconds?: number;
}
export interface Failure {
  code: string;
  values?: {};
}
export interface Why {
  code: string;
  values?: {};
  frameSize?: number;
  mix?: string;
}
export interface DeviceResult {
  reason?: string;
  failure?: Failure;
  why?: Why;
  deviceId: string;
  name: string;
  address: string;
  port: number;
  identity: 'address_only' | 'certificate';
  fingerprint?: string;
  state: 'waiting' | 'probing' | 'testing' | 'tested' | 'no_answer' | 'failed' | 'interrupted' | 'not_run';
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error';
  failedTest?: string;
  attempts: number;
  probes?: number;
  runId?: string;
  startedAt?: string;
  endedAt?: string;
}
