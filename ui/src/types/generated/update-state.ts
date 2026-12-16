/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * UpdateState — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface UpdateState {
  settings: UpdateSettings;
  availability: Availability | null;
  lastAttempt: Status | null;
  requestPending: boolean;
  runActive: boolean;
}
export interface UpdateSettings {
  check: boolean;
  automatic: boolean;
  source: string;
}
export interface Availability {
  checkedAt: string;
  running: string;
  latest?: string;
  available: boolean;
  notesUrl?: string;
  error?: string;
}
export interface Status {
  at: string;
  outcome: string;
  from: string;
  to?: string;
  error?: string;
}
