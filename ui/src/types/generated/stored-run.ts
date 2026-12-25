/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * StoredRun — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface StoredRun {
  id: string;
  testType: string;
  module: string;
  status: string;
  verdict?: string;
  error?: string;
  failure?: Failure;
  startedAt: string;
  completedAt: string;
  duration: number;
  interface?: string;
  peer?: string;
  peerPort?: number;
  deviceId?: string;
  fingerprint?: string;
  linkSpeed?: Speed;
  startedBy?: string;
  apiToken?: string;
  apiTokenId?: string;
  limitMarks?: boolean;
  stemVersion: string;
  stemCommit: string;
}
export interface Failure {
  code: string;
  values?: {};
}
export interface Speed {
  mbps: number;
  source: 'reported' | 'virtual' | 'entered';
  limit?: 'halfDuplex' | 'bondMember';
  tagBytes?: number;
  portMbps?: number;
}
