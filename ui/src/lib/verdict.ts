import type { StatusTone } from '@mustardseednetworks/ui-shared/StatusPill';
import type { TFunction } from 'i18next';
import type { TestResult } from '../types/api';

export type Verdict = NonNullable<TestResult['verdict']>;

/**
 * How a run's outcome reads, wherever it is shown. Only an explicit `pass` is
 * a pass (#2494): a run with no verdict, or one the operator ended, never is.
 */
export function runOutcome(
  t: TFunction<'common'>,
  run: { status: string; verdict?: Verdict },
): { tone: StatusTone; label: string } {
  if (run.status === 'stopped') {
    return { tone: 'warning', label: t('status.stopped') };
  }
  if (run.status === 'cancelled') {
    return { tone: 'warning', label: t('status.cancelled') };
  }
  switch (run.verdict) {
    case 'pass':
      return { tone: 'success', label: t('status.passed') };
    case 'fail':
      return { tone: 'error', label: t('status.failed') };
    case 'error':
      return { tone: 'error', label: t('status.error') };
    case 'notJudged':
      return { tone: 'unknown', label: t('status.notJudged') };
    default:
      return { tone: 'unknown', label: t('status.inconclusive') };
  }
}

/** How one test's outcome reads. A skipped test ran nothing. */
export function stepOutcome(
  t: TFunction<'common'>,
  step: { status: string; verdict?: Verdict },
): { tone: StatusTone; label: string } {
  return step.status === 'skipped'
    ? { tone: 'unknown', label: t('status.skipped') }
    : runOutcome(t, step);
}

/** Whether a run missed its criteria or did not measure at all. */
export function isFailure(verdict?: Verdict): boolean {
  return verdict === 'fail' || verdict === 'error';
}
