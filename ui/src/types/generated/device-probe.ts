/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * DeviceProbe — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface DeviceProbe {
  answer: 'answered' | 'no_answer' | 'failed';
  message?: string;
  hint?: string;
  failure?: Failure;
  framesSent: number;
  framesReceived: number;
  rttAvgUs?: number;
  fingerprint?: string;
  vlanId?: number;
  probedAt: string;
}
export interface Failure {
  code: string;
  values?: {};
}
