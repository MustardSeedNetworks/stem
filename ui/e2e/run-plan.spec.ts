import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import type { Stats } from '../src/types/generated/stats';
import { test } from './fixtures';
import { daemonStats, NO_BENCH, NO_BENCH_REASON, runSteps, startOnBench } from './helpers/bench';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * A two-step run plan, RFC 2544 throughput then latency, run for real (#1078
 * clause 3, plan row ST-2).
 *
 * The Go test `TestRunPlanStopsAfterFailedStep` drives the plan over HTTP with
 * a stubbed executor. This drives it from the operator's side against a daemon
 * that measures: tick two tests on the Benchmark page, start, and watch the
 * daemon run the steps in order. A plan is one module's tests: Run on a module
 * page starts only what is ticked there (stem#2177), so the plan that used to
 * span RFC 2544 and Y.1564 can no longer be built from the UI. The run plan is published on
 * `GET /api/v1/stats` (`steps[]`), which is what is asserted, beside the step
 * list the page renders from it.
 *
 * A step transition alone proves nothing: a zero-frame run once reported
 * `passed` (#1217) and an offered rate was once reported as measured (#1233).
 * So the first step must carry a measured, non-zero rate before the second is
 * accepted as running.
 *
 * It needs a licensed daemon with a dataplane and a reflector at the far end:
 *
 *   ./scripts/run-e2e-dataplane.sh --project=chromium -g 'run plan'
 */

test.describe('run plan', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  test('runs RFC 2544 throughput then latency, in order, each measuring', async ({ page }) => {
    // Two searches of about ten one-second trials for each of two sizes: on the
    // bench's 20 Mb/s line a search runs to its end, not to the generator's limit.
    test.setTimeout(180_000);

    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });

    // Throughput and latency only, two frame sizes, one-second trials.
    for (const id of ['rfc2544_frame_loss', 'rfc2544_back_to_back']) {
      await testCheckbox(page, id).uncheck();
    }
    await expect(testCheckbox(page, 'rfc2544_throughput')).toBeChecked();
    await expect(testCheckbox(page, 'rfc2544_latency')).toBeChecked();
    const rfc2544 = page.getByTestId('rfc2544-config-form');
    for (const size of ['128 B', '256 B', '1024 B', '1280 B', '1518 B (max)']) {
      await rfc2544.getByRole('checkbox', { name: size, exact: true }).uncheck();
    }
    await rfc2544.getByLabel('Duration per Test (s)').fill('1');
    await rfc2544.getByLabel('Warmup Duration (s)').fill('0');

    const suiteId = await startOnBench(page);

    // The daemon's plan is the operator's selection, in selection order.
    await expect
      .poll(async () => (await daemonStats(page)).steps?.map((step) => step.testType), {
        timeout: 15000,
      })
      .toEqual(['rfc2544_throughput', 'rfc2544_latency']);

    // The second step running after the first ended is the ordering claim; a
    // first step that fails skips the second. A busy machine cannot always drive
    // the link to its limit, and the search is then inconclusive: how fast the
    // machine is, is not this test's business (tests/c/test_search_host_loss.c
    // proves that a search passes, on a clock of its own).
    // Polled as one snapshot, so both statuses come from the same answer.
    let snapshot: Stats | undefined;
    await expect
      .poll(
        async () => {
          snapshot = await daemonStats(page);
          return snapshot.steps?.map((step) => step.status);
        },
        { timeout: 120_000, intervals: [250] },
      )
      .toEqual([expect.stringMatching(/^(passed|inconclusive)$/), 'running']);
    expect(snapshot?.testStatus).toBe('running');

    // ...and the first step measured something on the wire.
    const sweep = snapshot?.steps?.[0]?.result?.data as {
      frameSize: number;
      data: { maxRatePPS: number };
    }[];
    expect(sweep.map((entry) => entry.frameSize)).toEqual([64, 512]);
    for (const { frameSize, data } of sweep) {
      expect(data.maxRatePPS, `${frameSize}-byte frames measured no rate`).toBeGreaterThan(0);
    }

    // The page renders the same plan the daemon published.
    await expect(page.getByTestId('run-plan-step-0')).toHaveAttribute(
      'data-status',
      snapshot?.steps?.[0]?.status ?? '',
    );
    await expect(page.getByTestId('run-plan-step-1')).toHaveAttribute('data-status', 'running');

    // The second step finishes in the same run.
    const done = await runSteps(page, suiteId, 60_000);
    expect(done[0]?.status).toBe(snapshot?.steps?.[0]?.status);
    // The live step list closes with the run; the results card keeps the plan.
    await expect(page.getByTestId('run-plan-result-1')).toHaveAttribute(
      'data-status',
      done[1]?.status ?? '',
    );
  });
});
