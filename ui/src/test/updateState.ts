import type { UpdateState } from '../types/generated/update-state';

export function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** What the daemon says about updates while nothing goes on. */
export function updateState(overrides: Partial<UpdateState> = {}): UpdateState {
  return {
    settings: { mode: 'off', source: '/srv/stem-mirror' },
    availability: null,
    lastAttempt: null,
    cutShort: false,
    waiting: false,
    rollback: null,
    undone: null,
    pendingAction: null,
    runActive: false,
    waitingFor: null,
    updater: null,
    ...overrides,
  };
}
