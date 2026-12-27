/**
 * The runs the daemon has kept (GET /api/v1/runs), as the History page and the
 * export read them. The daemon records a run when it ends, so no browser has to
 * be open for it, and every browser sees the same history.
 */
import { authFetch } from '../stores/auth-store';
import type { TestResult } from '../types/api';
import type { StoredRun } from '../types/generated/stored-run';
import type {
  DSCPResult,
  Failure,
  PacketPath,
  TagResult,
  Why,
} from '../types/generated/test-result';
import { throwIfFailed } from './apiError';
import { whyOf } from './failureText';
import type { Verdict } from './verdict';

export const RUNS_ENDPOINT = '/api/v1/runs';

/** Where a run's PDF report is made. */
export function runReportEndpoint(id: string): string {
  return `${RUNS_ENDPOINT}/${encodeURIComponent(id)}/report`;
}

/** The React Query key of the history; a single run's key starts with it. */
export const RUNS_QUERY_KEY = ['runs'] as const;

export type Metrics = Record<string, number | string | boolean>;

/** One test of a stored run: what it measured, against what, and how it did. */
export interface HistoricalStep {
  testType: string;
  module: string;
  status: string;
  verdict?: Verdict;
  /** Why the verdict is not a pass. */
  reason?: string;
  /** That reason by its code, for one that has one. */
  failure?: Failure;
  why?: Why;
  /** Nobody asked the reflector how fast its link is. */
  farEndUnchecked?: boolean;
  /** The way its frames took through this computer, when that is known. */
  packetPath?: PacketPath;
  /** What became of the frames' VLAN tag, if they had one. */
  vlan?: TagResult;
  /** What became of their DSCP value, if one was chosen. */
  dscp?: DSCPResult;
  criteria?: Record<string, number>;
  metrics?: Metrics;
}

/** A stored run. Its metrics and steps are there once its result was read. */
export interface HistoricalResult extends Omit<StoredRun, 'verdict'> {
  verdict?: Verdict;
  metrics?: Metrics;
  steps?: HistoricalStep[];
  /** Its tests did not all take the same packet path. */
  packetPathsDiffer?: boolean;
  /** Why it was ended early, by its code. */
  why?: Why;
}

export interface RunHistory {
  runs: HistoricalResult[];
  /** How many runs the daemon keeps. */
  limit: number;
  leftOut?: LeftOut;
}

/** What a list does not show: another version wrote the files, or they are damaged. */
export interface LeftOut {
  count: number;
  folder: string;
}

type RunRecord = StoredRun & { result?: TestResult };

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
    failure: step.failure,
    why: whyOf(step),
    farEndUnchecked: step.result?.farEndUnchecked,
    packetPath: step.result?.packetPath,
    vlan: step.result?.vlan,
    dscp: step.result?.dscp,
    criteria: step.result?.criteria,
    metrics: metricsOf(step.result?.data),
  }));
}

function toHistorical({ result, verdict, ...run }: RunRecord): HistoricalResult {
  return {
    ...run,
    verdict: verdict as Verdict | undefined,
    metrics: metricsOf(result?.data),
    steps: result ? stepsOf(result) : undefined,
    packetPathsDiffer: result?.packetPathsDiffer,
    why: result?.why,
  };
}

/** The history, newest first; with `results`, every run's measurements too. */
export async function fetchRuns(
  options: { results?: boolean; signal?: AbortSignal } = {},
): Promise<RunHistory> {
  const response = await throwIfFailed(
    await authFetch(
      options.results ? `${RUNS_ENDPOINT}?results=true` : RUNS_ENDPOINT,
      options.signal ? { signal: options.signal } : {},
    ),
  );
  const body = (await response.json()) as Omit<RunHistory, 'runs'> & { runs: RunRecord[] };
  return { ...body, runs: body.runs.map(toHistorical) };
}

export async function fetchRun(id: string, signal?: AbortSignal): Promise<HistoricalResult> {
  const response = await throwIfFailed(
    await authFetch(`${RUNS_ENDPOINT}/${encodeURIComponent(id)}`, signal ? { signal } : {}),
  );
  return toHistorical((await response.json()) as RunRecord);
}

export async function deleteRun(id: string): Promise<void> {
  await throwIfFailed(
    await authFetch(`${RUNS_ENDPOINT}/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  );
}

export async function clearRuns(): Promise<void> {
  await throwIfFailed(await authFetch(RUNS_ENDPOINT, { method: 'DELETE' }));
}
