import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { PRO_FEATURES, stubLicence } from './helpers/license';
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
 * Opt-in, for the reasons `reflector-run.spec.ts` gives, plus one: the daemon
 * needs a Professional licence (RFC 2544 is Pro, and the E2E daemon is
 * deliberately unlicensed), a CGO dataplane, and a reflector at the far end.
 *
 *   STEM_E2E_RUN_PLAN_INTERFACE=eth0 STEM_E2E_RUN_PLAN_PEER=172.18.0.2 \
 *   E2E_BASE_URL=https://localhost:18644 \
 *     npx playwright test --project=chromium e2e/run-plan.spec.ts
 *
 * The bench is two Linux containers on one bridge, each running
 * `scripts/e2e-daemon.sh`: one runs `stem reflect -i eth0`, the other started
 * a trial with `stem license --trial` before its daemon and publishes its port.
 * `docs/audits/ST-2_RUN_PLAN_E2E_2026-09-25.md` records the commands.
 */

const IFACE = process.env.STEM_E2E_RUN_PLAN_INTERFACE ?? '';
const PEER = process.env.STEM_E2E_RUN_PLAN_PEER ?? '';

interface Step {
  testType: string;
  status: string;
  result?: { data?: Record<string, unknown> };
}

interface DaemonStats {
  testStatus?: string;
  suiteId?: string;
  steps?: Step[];
}

async function daemonStats(page: Page): Promise<DaemonStats> {
  const response = await page.request.get('/api/v1/stats');
  return (await response.json()) as DaemonStats;
}

const TERMINAL = ['completed', 'error', 'cancelled', 'stopped'];

test.describe('run plan', () => {
  test.skip(
    !IFACE || !PEER,
    'set STEM_E2E_RUN_PLAN_INTERFACE and STEM_E2E_RUN_PLAN_PEER to run a real plan against a reflector',
  );

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    // The bench daemon holds a trial licence; the stub only keeps the picker
    // live should its licence read race the page.
    await stubLicence(page, PRO_FEATURES);
    await useRole(page, 'test_master');
  });

  test('runs RFC 2544 throughput then latency, in order, each measuring', async ({ page }) => {
    // Two one-second-trial searches with their warmups.
    test.setTimeout(180_000);

    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });

    // Frame sizes stay at their defaults: the daemon measures only the first
    // (#1464). Throughput and latency only, one-second trials.
    for (const id of ['rfc2544_frame_loss', 'rfc2544_back_to_back']) {
      await testCheckbox(page, id).uncheck();
    }
    await expect(testCheckbox(page, 'rfc2544_throughput')).toBeChecked();
    await expect(testCheckbox(page, 'rfc2544_latency')).toBeChecked();
    const rfc2544 = page.getByTestId('rfc2544-config-form');
    await rfc2544.getByLabel('Duration per Test (s)').fill('1');
    await rfc2544.getByLabel('Number of Trials').fill('1');

    await page.getByTestId('interface-select').selectOption(IFACE);
    await page.getByTestId('peer-input').fill(PEER);
    const start = page.getByTestId('start-test-button');
    await expect(start).toBeEnabled();
    await start.click();

    // The daemon's plan is the operator's selection, in selection order.
    await expect
      .poll(async () => (await daemonStats(page)).steps?.map((step) => step.testType), {
        timeout: 15000,
      })
      .toEqual(['rfc2544_throughput', 'rfc2544_latency']);

    // The second step running after the first passed is the ordering claim.
    // Polled as one snapshot, so both statuses come from the same answer.
    let snapshot: DaemonStats = {};
    await expect
      .poll(
        async () => {
          snapshot = await daemonStats(page);
          return snapshot.steps?.map((step) => step.status);
        },
        { timeout: 120_000, intervals: [250] },
      )
      .toEqual(['passed', 'running']);
    expect(snapshot.testStatus).toBe('running');

    // ...and the step that passed measured something on the wire. With the
    // reflector stopped it still reports passed, at 0 pps (#1466), so this is
    // the assertion that fails on that bench, not the one above.
    const throughput = snapshot.steps?.[0]?.result?.data ?? {};
    expect(
      Number(throughput.MaxRatePPS),
      'RFC 2544 step reported no measured rate',
    ).toBeGreaterThan(0);

    // The page renders the same plan the daemon published.
    await expect(page.getByTestId('run-plan-step-0')).toHaveAttribute('data-status', 'passed');
    await expect(page.getByTestId('run-plan-step-1')).toHaveAttribute('data-status', 'running');

    // The second step finishes in the same run.
    let done: DaemonStats = {};
    await expect
      .poll(
        async () => {
          done = await daemonStats(page);
          return TERMINAL.includes(done.testStatus ?? '');
        },
        { timeout: 60_000 },
      )
      .toBe(true);
    expect(done.suiteId).toBe(snapshot.suiteId);
    expect(done.steps?.[0]?.status).toBe('passed');
    // The live step list closes with the run; the results card keeps the plan.
    await expect(page.getByTestId('run-plan-result-1')).toHaveAttribute(
      'data-status',
      done.steps?.[1]?.status ?? '',
    );
  });
});
