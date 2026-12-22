import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { TestResult } from '../types/api';
import { useHistoryStore, useRecordTestResult } from './history-store';

/**
 * A run reaches the History page because it ended (#1333).
 *
 * The recorder this replaces gated on `result.completedAt`, a field the daemon
 * never sent, so nothing was ever recorded and the page was permanently empty.
 * The daemon now stamps the run's own clock, and recording is driven by the
 * run reaching a terminal state — not by a browser noticing a timestamp.
 */

const completed: TestResult = {
  status: 'completed',
  testType: 'rfc2544_throughput',
  module: 'benchmark',
  verdict: 'pass',
  startedAt: '2026-09-18T10:00:00.000Z',
  completedAt: '2026-09-18T10:02:30.000Z',
  duration: 150000,
  data: { throughputMbps: 942.4, frameSize: 1518, verdict: 'pass' },
};

describe('useRecordTestResult', () => {
  beforeEach(() => {
    window.localStorage.clear();
    useHistoryStore.setState({ results: [], lastRecorded: null });
  });

  it('records a finished run with the daemon’s own timing', () => {
    renderHook(() => useRecordTestResult(completed, 'completed'));

    const [recorded] = useHistoryStore.getState().results;
    expect(recorded).toMatchObject({
      testType: 'rfc2544_throughput',
      module: 'benchmark',
      status: 'completed',
      verdict: 'pass',
      startedAt: '2026-09-18T10:00:00.000Z',
      completedAt: '2026-09-18T10:02:30.000Z',
      duration: 150000,
    });
  });

  it('carries the run’s scalar measurements into the metrics panel', () => {
    renderHook(() => useRecordTestResult(completed, 'completed'));

    expect(useHistoryStore.getState().results[0]?.metrics).toEqual({
      throughputMbps: 942.4,
      frameSize: 1518,
      verdict: 'pass',
    });
  });

  it('records a stopped run: the operator ended it, so it happened', () => {
    renderHook(() =>
      useRecordTestResult({ ...completed, status: 'stopped', verdict: undefined }, 'stopped'),
    );

    expect(useHistoryStore.getState().results).toHaveLength(1);
    expect(useHistoryStore.getState().results[0]?.status).toBe('stopped');
  });

  it('does not record while a run is in flight, even holding a finished payload', () => {
    // The run state is the authority, not a field in the payload. The shell
    // keeps the last result until the next run reaches `starting`, so a
    // payload carrying `completedAt` can be in hand while the daemon is
    // already running again — and trusting the timestamp over the state is
    // the mistake #1333 was made of.
    renderHook(() => useRecordTestResult({ ...completed, status: 'running' }, 'running'));

    expect(useHistoryStore.getState().results).toHaveLength(0);
  });

  it('does not record the same run twice across a reload', () => {
    // A reload restores the persisted runs but not `lastRecorded`, and the
    // daemon still answers with the terminal result the page already holds.
    renderHook(() => useRecordTestResult(completed, 'completed'));
    useHistoryStore.setState({ lastRecorded: null });
    renderHook(() => useRecordTestResult(completed, 'completed'));

    expect(useHistoryStore.getState().results).toHaveLength(1);
  });

  it('records the finished run once however often the shell re-renders', () => {
    const { rerender } = renderHook(() => useRecordTestResult(completed, 'completed'));
    act(() => {
      rerender();
      rerender();
    });

    expect(useHistoryStore.getState().results).toHaveLength(1);
  });

  // #2495: a run started from a module page is a plan, and the plan's name and
  // empty top-level data were all that reached Results.
  it('records each test of a run with its verdict, limits and measurements', () => {
    const planned: TestResult = {
      ...completed,
      testType: 'tsn_latency, y1564_config',
      module: 'certify, servicetest',
      status: 'error',
      verdict: 'fail',
      data: undefined,
      steps: [
        {
          testType: 'tsn_latency',
          module: 'certify',
          status: 'failed',
          error: 'the service did not meet its acceptance criteria',
          result: {
            status: 'completed',
            verdict: 'fail',
            criteria: { maxLatencyNs: 1_000_000 },
            data: { LatencyMaxNs: 2_194_537, OverallPassed: false },
          },
        },
        {
          testType: 'y1564_config',
          module: 'servicetest',
          status: 'passed',
          result: {
            status: 'completed',
            verdict: 'pass',
            data: { ServicePass: true, Steps: [{ FLRPct: 0 }, { FLRPct: 0.01 }] },
          },
        },
      ],
    };
    renderHook(() => useRecordTestResult(planned, 'error'));

    const [recorded] = useHistoryStore.getState().results;
    expect(recorded).toMatchObject({ testType: 'tsn_latency, y1564_config', verdict: 'fail' });
    expect(recorded.steps).toEqual([
      {
        testType: 'tsn_latency',
        module: 'certify',
        status: 'failed',
        verdict: 'fail',
        reason: 'the service did not meet its acceptance criteria',
        criteria: { maxLatencyNs: 1_000_000 },
        metrics: { LatencyMaxNs: 2_194_537, OverallPassed: false },
      },
      {
        testType: 'y1564_config',
        module: 'servicetest',
        status: 'passed',
        verdict: 'pass',
        reason: undefined,
        criteria: undefined,
        metrics: { ServicePass: true, 'Steps[0].FLRPct': 0, 'Steps[1].FLRPct': 0.01 },
      },
    ]);
  });
});
