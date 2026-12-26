import { execFile } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import type { TestResultResponse } from '../src/types/generated/test-result';
import { test } from './fixtures';
import { BENCH, NO_BENCH, NO_BENCH_REASON, runSteps, startOnBench } from './helpers/bench';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * A run that misses its criteria is reported as failed (#2494).
 *
 * Every certify run used to end Passed whatever it measured, and nothing here
 * would have noticed: module-runs.spec.ts only ran tests expected to pass. The
 * limits below are ones no link can meet, so the measurement is real and the
 * verdict does not depend on the host.
 */

const STEM = fileURLToPath(new URL('../../bin/stem', import.meta.url));

interface CliRun {
  exitCode: number;
  result: TestResultResponse;
}

/** Run `stem test` against the bench's peer, as an operator would at a shell. */
function stemTest(...options: string[]): Promise<CliRun> {
  const args = ['test', '-i', BENCH.iface, '--peer', BENCH.peer, '--json', ...options];
  return new Promise((done, fail) => {
    execFile(
      STEM,
      args,
      { env: { ...process.env, STEM_DATA_DIR: process.env.STEM_E2E_DATA_DIR } },
      (error, stdout, stderr) => {
        const exitCode = error ? error.code : 0;
        if (typeof exitCode !== 'number') {
          fail(error);
          return;
        }
        try {
          done({ exitCode, result: JSON.parse(stdout) as TestResultResponse });
        } catch {
          fail(new Error(`stem test exited ${exitCode} with no result: ${stderr}`));
        }
      },
    );
  });
}

test.describe('a run is judged by its criteria', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test('a missed limit is shown as failed on the page and in Results', async ({ page }) => {
    test.setTimeout(120_000);
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    await page.goto('/tests/certify');
    const only = testCheckbox(page, 'tsn_latency');
    await expect(only).toBeEnabled();
    for (const box of await page.getByTestId(/^test-checkbox-/).all()) {
      await box.uncheck();
    }
    await only.check();
    const form = page.getByTestId('tsn-config-form');
    await form.getByLabel('Duration (s)').fill('1');
    await form.getByLabel('Max Latency (ns)').fill('1');
    // The page may not run on limits that disagree with each other.
    await expect(page.getByTestId('run-blocked-reason')).toBeVisible();
    await form.getByLabel('Max Mean Deviation (ns)').fill('1');

    const suiteId = await startOnBench(page);
    const [step] = await runSteps(page, suiteId, 60_000);

    // It measured a latency, and judged it against the limit that was set.
    expect(step?.result?.criteria).toMatchObject({ maxLatencyNs: 1 });
    const data = step?.result?.data as Record<string, unknown>;
    expect(Number(data.latencyMaxNs)).toBeGreaterThan(1);
    expect(step?.status).toBe('failed');
    expect(step?.result?.verdict).toBe('fail');

    const card = page.getByTestId('test-results');
    await expect(page.getByTestId('run-plan-result-0')).toHaveAttribute('data-status', 'failed');
    // Once for the run, once for its one test.
    await expect(card.getByText('Failed', { exact: true })).toHaveCount(2);
    await expect(card.getByText('Passed', { exact: true })).toHaveCount(0);

    // The stored run says the same after a full page load.
    await page.goto('/results');
    const detail = page.getByTestId('history-detail');
    await expect(detail).toContainText('tsn_latency');
    await expect(detail.getByText('Failed', { exact: true })).toHaveCount(2);
    await expect(detail.getByText('Passed', { exact: true })).toHaveCount(0);
  });

  test('stem test exits 1 for a missed limit, and 0 for a met one', async () => {
    test.setTimeout(120_000);
    const service = ['-t', 'y1564_config', '--cir', '1', '--duration', '1', '--frame-sizes', '128'];

    // The least limit there is. No frame goes through two programs and back in 1 µs.
    const missed = await stemTest(...service, '--fd-threshold', '0.001');
    expect(missed.result.verdict).toBe('fail');
    expect(missed.result.steps?.[0]?.status).toBe('failed');
    expect(missed.exitCode).toBe(1);

    // The same service with limits a virtual link meets, so the first exit is
    // the verdict and not a command that always fails.
    const met = await stemTest(
      ...[...service, '--fd-threshold', '1000', '--fdv-threshold', '1000'],
      ...['--flr-threshold', '1'],
    );
    expect(met.result.verdict).toBe('pass');
    expect(met.exitCode).toBe(0);
  });
});
