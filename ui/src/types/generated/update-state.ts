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
  cutShort: boolean;
  waiting: boolean;
  rollback: RollbackPoint | null;
  undone: UndoneUpdate | null;
  pendingAction: ('install' | 'rollback') | null;
  runActive: boolean;
  waitingFor: 'reflector_in_use' | null;
  updater: UpdaterDown | null;
}
export interface UpdateSettings {
  mode: ('off' | 'check' | 'automatic') | null;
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
  cause?: string;
  process?: number;
  nextTry?: string;
}
export interface RollbackPoint {
  version: string;
  replacedBy: string;
  at: string;
}
export interface UndoneUpdate {
  version: string;
  at: string;
  cause: 'start_limit' | 'start_silent' | 'cut_short' | 'no_room' | 'failed';
  held: boolean;
  until?: string;
  room?: number;
}
export interface UpdaterDown {
  state: 'missing' | 'off' | 'failed';
  name: string;
  fix?: string;
  log?: string;
  shell?: 'posix' | 'powershell-admin';
}
