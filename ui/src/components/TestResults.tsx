/**
 * @fileoverview TestResults — the outcome of the run, under a page that runs tests.
 * @description Renders the latest test result, or one sentence about a run that
 *              has not produced one yet. With nothing to say (idle, no result)
 *              it renders nothing: a strip reading "no tests running" under
 *              every route was a dead region. Extracted from App.tsx during the
 *              W5.5 providers+routing decomposition.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license BUSL-1.1
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { failureText, whyOf } from '../lib/failureText';
import { linkSpeedText } from '../lib/linkSpeedText';
import { useModuleLabel } from '../lib/useModuleLabel';
import { useTestName } from '../lib/useTestName';
import { runOutcome, stepOutcome } from '../lib/verdict';
import type { Stats, TestResult } from '../types/api';
import type { RunPlanStep } from '../types/generated/test-result';
import { ActionErrorNotice } from './ActionErrorNotice';
import { DscpResultNote } from './DscpResultNote';
import { TagNote } from './TagNote';
import { PathsDifferNote, TestPacketPath } from './TestPacketPath';
import { TwoWayRates, type TwoWayResult } from './TwoWayRates';

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

/**
 * The longest test-host stall in a Y.1564 result that could alone fail FD or
 * FDV, or null when no step and no performance half is host-limited (#1717).
 * The daemon returns a config result (`Steps`), a performance result, or both
 * under `config` and `performance`; the dataplane structs carry no JSON tags,
 * so the keys are the Go field names.
 */
export function hostLimitedStallMs(data: unknown): number | null {
  if (!isRecord(data)) return null;
  const halves =
    'config' in data || 'performance' in data ? [data.config, data.performance] : [data];
  const measurements = halves.flatMap((half) =>
    isRecord(half) && Array.isArray(half.steps) ? half.steps : [half],
  );
  let longest: number | null = null;
  for (const m of measurements) {
    if (isRecord(m) && m.hostLimited === true && typeof m.hostStallMaxMs === 'number') {
      longest = Math.max(longest ?? 0, m.hostStallMaxMs);
    }
  }
  return longest;
}

function HostLimitedWarning({
  data,
  className,
}: {
  data: unknown;
  className?: string;
}): ReactElement | null {
  const { t } = useTranslation('common');
  const stallMs = hostLimitedStallMs(data);
  if (stallMs === null) return null;
  return (
    <Alert tone="warning" className={className} data-testid="host-limited-warning">
      {t('results.hostLimited', { ms: stallMs.toFixed(1) })}
    </Alert>
  );
}

/** Why the run failed, as the daemon's stats give it. */
export type RunError = Pick<Stats, 'errorMessage' | 'errorHint' | 'failure'>;

/**
 * What this computer can itself have added to the delays of an RFC 2544 latency
 * result, the largest of its loads in ms, or null for any other result.
 */
export function hostDelayMs(data: unknown): { mean: number; max: number } | null {
  if (!Array.isArray(data)) return null;
  const shares = data.flatMap((m) =>
    isRecord(m) && typeof m.hostMeanNs === 'number' && typeof m.hostMaxNs === 'number'
      ? [{ mean: m.hostMeanNs / 1e6, max: m.hostMaxNs / 1e6 }]
      : [],
  );
  if (shares.length === 0) return null;
  return {
    mean: Math.max(...shares.map((s) => s.mean)),
    max: Math.max(...shares.map((s) => s.max)),
  };
}

function HostDelayNote({ data }: { data: unknown }): ReactElement | null {
  const { t, i18n } = useTranslation('common');
  const share = hostDelayMs(data);
  if (share === null) return null;
  const ms = new Intl.NumberFormat(i18n.language, {
    minimumFractionDigits: 3,
    maximumFractionDigits: 3,
  });
  return (
    <p className="mt-1 text-sm text-text-muted" data-testid="host-delay-note">
      {t('results.hostDelay', { mean: ms.format(share.mean), max: ms.format(share.max) })}
    </p>
  );
}

export interface TestResultsProps {
  testStatus: Stats['testStatus'];
  result: TestResult | null;
  runError?: RunError | undefined;
}

/** Why a test is no pass. A link that fell is no error, and is told as a remark. */
function StepReason({ step }: { step: RunPlanStep }): ReactElement {
  const error = step.error
    ? failureText(step.failure, { message: step.error }, whyOf(step))
    : undefined;
  const remark = step.error
    ? undefined
    : failureText(step.failure, { message: step.result?.message }, whyOf(step));
  return (
    <>
      {error?.message ? (
        <p className="mt-1 text-sm text-status-error-strong">{error.message}</p>
      ) : null}
      {remark?.message ? <p className="mt-1 text-sm text-text-muted">{remark.message}</p> : null}
    </>
  );
}

export function TestResults({
  testStatus,
  result,
  runError = {},
}: TestResultsProps): ReactElement | null {
  const { t } = useTranslation('common');
  const moduleLabel = useModuleLabel();
  const testName = useTestName();
  if (!result) {
    const failed = failureText(runError.failure, { hint: runError.errorHint });
    // A run that has begun but has no result yet: what is happening, in one
    // sentence. Idle has nothing to say, so it renders nothing.
    switch (testStatus) {
      case 'starting':
        return <Alert tone="info">{t('results.placeholder.starting')}</Alert>;
      case 'running':
        return <Alert tone="info">{t('results.placeholder.running')}</Alert>;
      case 'cancelled':
        return <Alert tone="warning">{t('results.placeholder.cancelled')}</Alert>;
      case 'stopped':
        return <Alert tone="warning">{t('results.placeholder.stopped')}</Alert>;
      case 'error':
        return (
          <ActionErrorNotice
            error={{
              message: failed.message ?? t('results.placeholder.error'),
              ...(failed.hint ? { hint: failed.hint } : {}),
            }}
          />
        );
      default:
        return null;
    }
  }

  const outcome = runOutcome(t, result);
  const error = failureText(
    result.failure,
    { message: result.error, hint: runError.errorHint },
    result.error ? result.why : undefined,
  );

  return (
    <Card
      title={t('labels.testResults')}
      headerAction={<StatusPill tone={outcome.tone} label={outcome.label} />}
      data-testid="test-results"
    >
      <p className="text-base font-semibold text-text-primary">
        {result.testType && testName(result.testType)}
      </p>
      <p className="text-sm text-text-muted">
        {t('results.moduleName', { module: moduleLabel(result.module) })}
      </p>

      {result.linkSpeed ? (
        <p className="text-sm text-text-muted" data-testid="result-link-speed">
          {linkSpeedText(t, result.linkSpeed)}
        </p>
      ) : null}

      <PathsDifferNote differ={result.packetPathsDiffer} />
      <HostLimitedWarning data={result.data} className="mt-3" />
      <HostDelayNote data={result.data} />

      {error.message ? (
        <ActionErrorNotice
          className="mt-3"
          error={{ message: error.message, ...(error.hint ? { hint: error.hint } : {}) }}
        />
      ) : null}

      {result.steps && result.steps.length > 0 ? (
        <ul
          className="mt-4 divide-y divide-hairline border-t border-hairline"
          aria-label={t('accessibility.runPlanResults')}
        >
          {result.steps.map((step, index) => (
            <li
              key={`${step.testType}-${index}`}
              data-testid={`run-plan-result-${index}`}
              data-status={step.status}
              className="py-3"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-text-primary">{testName(step.testType)}</span>
                <StatusPill
                  {...stepOutcome(t, { status: step.status, verdict: step.result?.verdict })}
                />
              </div>
              <StepReason step={step} />
              {step.result?.farEndUnchecked ? (
                <p className="mt-1 text-sm text-text-muted">{t('link.farEndUnchecked')}</p>
              ) : null}
              <TestPacketPath path={step.result?.packetPath} differs={result.packetPathsDiffer} />
              <TagNote tag={step.result?.vlan} />
              <DscpResultNote dscp={step.result?.dscp} />
              <HostLimitedWarning data={step.result?.data} className="mt-2" />
              <HostDelayNote data={step.result?.data} />
              {step.testType === 'two_way_throughput' && step.result?.data ? (
                <TwoWayRates
                  result={step.result.data as TwoWayResult}
                  failed={step.result.verdict === 'fail'}
                />
              ) : null}
              {step.result?.data ? (
                <pre className="mt-2 max-w-full overflow-auto text-xs text-text-muted">
                  {JSON.stringify(step.result.data, null, 2)}
                </pre>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </Card>
  );
}
