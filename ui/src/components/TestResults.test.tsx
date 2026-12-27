import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { TestResult } from '../types/api';
import { hostDelayMs, hostLimitedStallMs, TestResults } from './TestResults';

/**
 * TestResults — the panel that has to say why a run produced nothing (#1081).
 *
 * `fetchTestResult` used to return on a non-2xx and log the failure as
 * "non-critical", so a daemon that could not produce a result left the panel
 * showing the same placeholder as a machine with no run at all. It now builds
 * a visible failed result — `Result unavailable (HTTP 500)` — and a stats-side
 * daemon error is carried into `result.error` when the result body omits it.
 *
 * Nothing rendered that. This component had no test file, so the last step of
 * the path — the sentence reaching the screen — was the untested one.
 */
function result(overrides: Partial<TestResult> = {}): TestResult {
  return {
    testType: 'rfc2544_throughput',
    module: 'benchmark',
    status: 'completed',
    verdict: 'pass',
    ...overrides,
  };
}

describe('TestResults', () => {
  afterEach(cleanup);

  it("shows the failed run's next step under its message, with the message as the headline", () => {
    render(
      <TestResults
        testStatus="error"
        runError={{
          errorMessage: 'Interface eth0 is not approved.',
          errorHint: 'Run `sudo stem attachment-policy add eth0`.',
        }}
        result={result({
          status: 'error',
          verdict: 'fail',
          error: 'Interface eth0 is not approved.',
        })}
      />,
    );

    expect(screen.getByTestId('action-error')).toHaveTextContent('Interface eth0 is not approved.');
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('attachment-policy add eth0');
  });

  it('renders a result the daemon could not return, with its status', () => {
    render(
      <TestResults
        testStatus="error"
        result={result({
          testType: 'run_plan',
          module: 'orchestrator',
          status: 'error',
          verdict: 'error',
          error: 'Result unavailable (HTTP 500)',
        })}
      />,
    );

    expect(screen.getByText('Result unavailable (HTTP 500)')).toBeInTheDocument();
    expect(screen.getByText('Error')).toBeInTheDocument();
    // Not the "no result yet" placeholder, which is what a swallowed failure
    // used to leave behind.
    expect(screen.queryByText(/An error occurred during the test/)).toBeNull();
  });

  it('renders the daemon error carried over from stats', () => {
    render(
      <TestResults
        testStatus="error"
        result={result({ status: 'error', verdict: 'fail', error: 'Latency measurement failed' })}
      />,
    );

    expect(screen.getByText('Latency measurement failed')).toBeInTheDocument();
  });

  it('renders a per-step error inside the run plan', () => {
    render(
      <TestResults
        testStatus="error"
        result={result({
          testType: 'run_plan',
          module: 'orchestrator',
          status: 'error',
          verdict: 'fail',
          steps: [
            { testType: 'rfc2544_throughput', module: 'benchmark', status: 'passed' },
            {
              testType: 'rfc2544_latency',
              module: 'benchmark',
              status: 'failed',
              error: 'no reply from peer',
            },
          ],
        })}
      />,
    );

    expect(screen.getByText('no reply from peer')).toBeInTheDocument();
  });

  it('names each test as its picker does', () => {
    const step = { testType: 'two_way_throughput', module: 'certify', status: 'passed' };
    render(
      <TestResults
        testStatus="completed"
        result={result({ testType: 'rfc2544_latency', steps: [step] })}
      />,
    );

    expect(screen.getByText('RFC 2544: Latency')).toBeInTheDocument();
    expect(screen.getByText('Two-Way Throughput, Paired Reflector')).toBeInTheDocument();
    expect(screen.queryByText(/rfc2544_latency|two_way_throughput/)).toBeNull();
  });

  // Only an explicit pass is a pass (#2494), and the pill is the one place an
  // operator reads it.
  it.each([
    ['completed', 'pass', 'Passed'],
    ['error', 'fail', 'Failed'],
    ['error', 'error', 'Error'],
    ['completed', 'inconclusive', 'No verdict'],
    ['completed', undefined, 'No verdict'],
    ['cancelled', 'inconclusive', 'Cancelled'],
  ] as const)('labels a %s run with verdict %s as %s', (status, verdict, label) => {
    render(<TestResults testStatus={status} result={result({ status, verdict })} />);

    expect(screen.getByText(label)).toBeInTheDocument();
    if (verdict !== 'pass') {
      expect(screen.queryByText('Passed')).toBeNull();
    }
  });

  it('says why a step has no verdict', () => {
    render(
      <TestResults
        testStatus="completed"
        result={result({
          testType: 'run_plan',
          verdict: 'inconclusive',
          steps: [
            {
              testType: 'udp_probe',
              module: 'measure',
              status: 'inconclusive',
              result: {
                status: 'completed',
                verdict: 'inconclusive',
                message: 'measured, with no acceptance criteria to judge it against',
              },
            },
          ],
        })}
      />,
    );

    expect(screen.getByText(/no acceptance criteria/)).toBeInTheDocument();
    expect(screen.queryByText('Passed')).toBeNull();
  });

  // A stopped run has no verdict: a reflector's start acknowledgement used to
  // read as PASSED over a run the operator had stopped (#1248).
  it('says a stopped run was stopped rather than claiming it passed', () => {
    render(
      <TestResults
        testStatus="stopped"
        result={result({
          testType: 'reflect',
          module: 'reflector',
          status: 'stopped',
          verdict: 'pass',
        })}
      />,
    );

    expect(screen.getByText('Stopped')).toBeInTheDocument();
    expect(screen.queryByText('Passed')).toBeNull();
  });

  // Each waiting state says something different, because "nothing here yet"
  // and "the run failed" are not the same message to an operator.
  it.each([
    ['starting', /Test is starting/],
    ['running', /Test in progress/],
    ['cancelled', /Test cancelled/],
    ['stopped', /Stopped by the operator/],
    ['error', /An error occurred during the test/],
  ] as const)('says what is happening while %s and no result exists', (status, expected) => {
    render(<TestResults testStatus={status} result={null} />);

    expect(screen.getByText(expected)).toBeInTheDocument();
  });

  // Idle with no result has nothing to say: a strip reading "no tests running"
  // under every page was a dead region.
  it('renders nothing while idle and no result exists', () => {
    const { container } = render(<TestResults testStatus="idle" result={null} />);

    expect(container).toBeEmptyDOMElement();
  });

  // A Y.1564 reply is timestamped when it is polled, so a stalled test host
  // adds delay the path never did (#1717). The daemon flags it; the card has
  // to say so, or FAILED over a busy host reads as a bad circuit.
  describe('test-host stall', () => {
    const step = (hostLimited: boolean, stallMs: number) => ({
      step: 1,
      fdAvgMs: 4.1,
      hostStallMaxMs: stallMs,
      hostLimited: hostLimited,
    });

    it.each([
      [
        'a config result',
        { serviceId: 1, steps: [step(false, 0.4), step(true, 17.25), step(true, 9)] },
        17.25,
      ],
      [
        'a run stored before empty parts were left out',
        { config: { steps: [], excess: null, policing: null }, performance: null },
        null,
      ],
      ['a run whose performance test did not run', { config: { steps: [] } }, null],
      ['a performance result', { serviceId: 1, hostStallMaxMs: 31, hostLimited: true }, 31],
      [
        'a combined result',
        {
          config: { steps: [step(true, 12)] },
          performance: { hostStallMaxMs: 20.5, hostLimited: true },
        },
        20.5,
      ],
      [
        'a clean result',
        {
          config: { steps: [step(false, 2)] },
          performance: { hostStallMaxMs: 3, hostLimited: false },
        },
        null,
      ],
      ['a result without the fields', { throughputMbps: 940 }, null],
      ['no data', undefined, null],
    ] as const)('finds the longest host-limited stall in %s', (_name, data, expected) => {
      expect(hostLimitedStallMs(data)).toBe(expected);
    });

    it('warns on a host-limited result and leaves the verdict alone', () => {
      render(
        <TestResults
          testStatus="completed"
          result={result({
            testType: 'y1564_perf',
            module: 'certify',
            verdict: 'fail',
            data: { hostStallMaxMs: 31, hostLimited: true },
          })}
        />,
      );

      expect(screen.getByTestId('host-limited-warning')).toHaveTextContent(
        'The test host stalled for up to 31.0 ms',
      );
      expect(screen.getByText('Failed')).toBeInTheDocument();
    });

    it('warns inside the run-plan step that was host-limited', () => {
      render(
        <TestResults
          testStatus="completed"
          result={result({
            testType: 'run_plan',
            module: 'orchestrator',
            steps: [
              { testType: 'rfc2544_throughput', module: 'benchmark', status: 'passed' },
              {
                testType: 'y1564_config',
                module: 'certify',
                status: 'failed',
                result: { status: 'completed', data: { steps: [step(true, 8)] } },
              },
            ],
          })}
        />,
      );

      const warnings = screen.getAllByTestId('host-limited-warning');
      expect(warnings).toHaveLength(1);
      expect(screen.getByTestId('run-plan-result-1')).toContainElement(warnings[0] ?? null);
    });

    it('says nothing when the host kept up', () => {
      render(
        <TestResults
          testStatus="completed"
          result={result({
            testType: 'y1564_perf',
            data: { hostStallMaxMs: 3, hostLimited: false },
          })}
        />,
      );

      expect(screen.queryByTestId('host-limited-warning')).toBeNull();
    });

    it.each([
      ['a loss curve', [{ offeredPct: 100, hostLossPct: 0 }]],
      ['a run stored before the fields', [{ loadPct: 100, latency: {} }]],
      ['no loads', []],
      ['another result', { hostMeanNs: 1, hostMaxNs: 1 }],
    ])('gives no share of a delay for %s', (_name, data) => {
      expect(hostDelayMs(data)).toBeNull();
    });
  });
});
