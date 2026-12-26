/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * CampaignList — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface CampaignList {
  campaigns: Summary[];
  limit: number;
  leftOut?: LeftOut;
}
export interface Summary {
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
export interface LeftOut {
  count: number;
  folder: string;
}
