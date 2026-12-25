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
  id: string;
  status: 'scheduled' | 'missed' | 'running' | 'completed' | 'cancelled' | 'interrupted';
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error';
  reason?: string;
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
}
export interface DeviceResult {
  deviceId: string;
  name: string;
  address: string;
  port: number;
  identity: 'address_only' | 'certificate';
  fingerprint?: string;
  state: 'waiting' | 'probing' | 'testing' | 'tested' | 'no_answer' | 'failed' | 'interrupted' | 'not_run';
  verdict?: 'pass' | 'fail' | 'inconclusive' | 'error';
  reason?: string;
  failure?: Failure;
  failedTest?: string;
  attempts: number;
  runId?: string;
  startedAt?: string;
  endedAt?: string;
}
export interface Failure {
  code: string;
  values?: {};
}
