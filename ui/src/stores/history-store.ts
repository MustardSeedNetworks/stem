/**
 * History Store
 *
 * Zustand store for completed test results. Persisted to localStorage under
 * the key the previous drawer used, so an operator's existing history
 * survives the move onto the History page.
 *
 * Recording lives here rather than in a component so that it does not depend
 * on any particular view being mounted — a result is recorded because a test
 * finished, not because a drawer happened to be open.
 */

import { useEffect } from 'react';
import { create } from 'zustand';
import { devtools } from 'zustand/middleware';
import type { Verdict } from '../lib/verdict';
import type { Stats, TestResult } from '../types/api';
import { logWarn } from '../utils/logger';

export type Metrics = Record<string, number | string | boolean>;

/** One test of a stored run: what it measured, against what, and how it did. */
export interface HistoricalStep {
  testType: string;
  module: string;
  status: string;
  verdict?: Verdict;
  /** Why the verdict is not a pass. */
  reason?: string;
  criteria?: Record<string, number>;
  metrics?: Metrics;
}

/** Test result record stored in history. */
export interface HistoricalResult {
  id: string;
  testType: string;
  module: string;
  status: string;
  startedAt?: string;
  completedAt?: string;
  duration?: number;
  verdict?: Verdict;
  error?: string;
  metrics?: Metrics;
  steps?: HistoricalStep[];
}

const STORAGE_KEY = 'stem-result-history';

/**
 * How many results this browser keeps. Exported because the History page
 * discloses the cap to the operator: the number in the copy is this
 * constant, not a literal that can drift away from it.
 */
export const HISTORY_MAX_ITEMS = 50;

/** A stored run, which until #2494 held `success` in place of a verdict. */
type StoredResult = HistoricalResult & { success?: boolean };

/**
 * The verdict a stored run can still support. `success: true` was recorded for
 * runs that missed their criteria and for runs with none, and the record holds
 * no per-test measurement to judge again, so it proves nothing and is dropped.
 * A run the daemon ended in error did not pass, whatever else is unknown.
 */
function withVerdict({ success: _success, ...run }: StoredResult): HistoricalResult {
  if (run.verdict || run.status !== 'error') {
    return run;
  }
  return { ...run, verdict: 'error' };
}

function load(): HistoricalResult[] {
  if (typeof window === 'undefined') {
    return [];
  }
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (!stored) {
      return [];
    }
    const parsed = JSON.parse(stored) as StoredResult[];
    return Array.isArray(parsed) ? parsed.map(withVerdict) : [];
  } catch (error) {
    // A corrupt entry must not take the app down; an empty history is recoverable.
    logWarn('Stored run history unreadable; starting empty', {
      component: 'history-store',
      additionalData: { error: error instanceof Error ? error.message : 'storage failed' },
    });
    return [];
  }
}

function save(results: HistoricalResult[]): void {
  if (typeof window === 'undefined') {
    return;
  }
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(results.slice(0, HISTORY_MAX_ITEMS)));
  } catch (error) {
    // Storage full or blocked — the in-memory history still works this session.
    logWarn('Run history could not be saved', {
      component: 'history-store',
      additionalData: { error: error instanceof Error ? error.message : 'storage failed' },
    });
  }
}

interface HistoryState {
  results: HistoricalResult[];
  /** completedAt of the last result recorded, so one run is not stored twice. */
  lastRecorded: string | null;
}

interface HistoryActions {
  record: (result: Omit<HistoricalResult, 'id'>) => void;
  remove: (id: string) => void;
  clear: () => void;
  /** Re-reads the archive from storage (another tab may have recorded a run). */
  reload: () => void;
}

export type HistoryStore = HistoryState & HistoryActions;

export const useHistoryStore = create<HistoryStore>()(
  devtools(
    (set, get) => ({
      results: load(),
      lastRecorded: null,
      record: (result) => {
        if (!result.completedAt || result.completedAt === get().lastRecorded) {
          return;
        }
        const id = `${result.completedAt}-${result.testType}`;
        // A reload re-reads the daemon's still-terminal result, and
        // `lastRecorded` does not survive the reload — the persisted runs do.
        // Without this the same run comes back as a second row sharing its id.
        if (get().results.some((existing) => existing.id === id)) {
          return;
        }
        const results = [{ id, ...result }, ...get().results].slice(0, HISTORY_MAX_ITEMS);
        save(results);
        set({ results, lastRecorded: result.completedAt }, false, 'record');
      },
      remove: (id) => {
        const results = get().results.filter((r) => r.id !== id);
        save(results);
        set({ results }, false, 'remove');
      },
      reload: () => set({ results: load() }, false, 'reload'),
      clear: () => {
        save([]);
        set({ results: [] }, false, 'clear');
      },
    }),
    { name: 'history-store' },
  ),
);

/**
 * The states in which a run has ended, mirroring the daemon's own
 * `runHasEnded` (internal/api/run_timing.go). A run is recorded because it
 * reached one of these, not because a timestamp happened to be present: the
 * recorder this replaces gated on `completedAt`, which the daemon never sent,
 * so the History page could never show a row (#1333).
 */
const TERMINAL_STATUSES: ReadonlySet<string> = new Set([
  'completed',
  'error',
  'stopped',
  'cancelled',
]);

/**
 * A run's measurements, as the detail pane and the export read them.
 *
 * `data` is whatever the module computed: Y.1564 nests its steps and RFC 2544
 * returns a row per frame size. Every scalar is kept, named by its path
 * (`Steps[0].FLRPct`), as `stem test` prints them.
 */
function metricsOf(data: unknown): Metrics | undefined {
  const metrics: Metrics = {};
  const collect = (value: unknown, path: string): void => {
    if (Array.isArray(value)) {
      value.forEach((item, index) => {
        collect(item, `${path}[${index}]`);
      });
    } else if (typeof value === 'object' && value !== null) {
      for (const [key, item] of Object.entries(value)) {
        collect(item, path ? `${path}.${key}` : key);
      }
    } else if (
      path &&
      (typeof value === 'number' || typeof value === 'string' || typeof value === 'boolean')
    ) {
      metrics[path] = value;
    }
  };
  collect(data, '');
  return Object.keys(metrics).length > 0 ? metrics : undefined;
}

/** The tests of a run, each with its own outcome (#2495). */
function stepsOf(result: TestResult): HistoricalStep[] | undefined {
  return result.steps?.map((step) => ({
    testType: step.testType,
    module: step.module,
    status: step.status,
    verdict: step.result?.verdict,
    reason: step.error || step.result?.message,
    criteria: step.result?.criteria,
    metrics: metricsOf(step.result?.data),
  }));
}

/**
 * Records a run as it ends. Called once, high in the tree, so recording does
 * not depend on the History page being open.
 *
 * The timing is the daemon's: stem is a measurement instrument, and a browser
 * clock stamping the end of a run would report the moment the answer arrived
 * rather than the moment the run finished.
 */
export function useRecordTestResult(result: TestResult | null, status: Stats['testStatus']): void {
  const record = useHistoryStore((s) => s.record);
  useEffect(() => {
    if (!result || !TERMINAL_STATUSES.has(status) || !result.completedAt) {
      return;
    }
    record({
      testType: result.testType ?? status,
      module: result.module ?? '',
      status: result.status,
      startedAt: result.startedAt,
      completedAt: result.completedAt,
      duration: result.duration,
      verdict: result.verdict,
      error: result.error,
      metrics: metricsOf(result.data),
      steps: stepsOf(result),
    });
  }, [result, status, record]);
}
