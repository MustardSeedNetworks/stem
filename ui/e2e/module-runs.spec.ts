import { readFile } from 'node:fs/promises';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { daemonStats, NO_BENCH, NO_BENCH_REASON, runSteps, startOnBench } from './helpers/bench';
import { pdfText } from './helpers/pdf';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * Every test module runs for real, from its page to Results (G-34).
 *
 * The suite's daemon can refuse a start but never run one, so trafficgen,
 * measure, certify and servicetest had never been started by any E2E. Each case
 * picks one test on the module's page, shortens it, runs it against the peer
 * and requires frames that came back: a run that measured nothing can still
 * end `passed` (#1466). RFC 2544 is run-plan.spec.ts.
 */

type Data = Record<string, unknown>;

interface ModuleRun {
  route: string;
  test: string;
  configure: (page: Page) => Promise<void>;
  /** A test with no acceptance criteria measures and passes no judgement. */
  verdict: 'pass' | 'inconclusive';
  /** How many limits the run is judged by, for a test that marks each one. */
  limits?: number;
  /** Frames the peer returned, read from the step's result. */
  returned: (data: Data) => unknown;
  timeout: number;
}

/** A sweep reports one entry per frame size; its measurement is under `data`. */
function firstSize(data: unknown): Data {
  return (data as { data: Data }[])[0]?.data ?? {};
}

/** One short step for each rate, and limits a virtual link meets. */
async function configureService(page: Page): Promise<void> {
  const form = page.getByTestId('y1564-config-form');
  for (const size of ['256 B', '512 B', '1024 B', '1280 B', '1518 B (max)']) {
    await form.getByRole('checkbox', { name: size, exact: true }).uncheck();
  }
  await form.getByLabel('Config Step Duration (s)').fill('1');
  // Limits a virtual link on a shared runner meets. At the defaults the
  // verdict is the host's scheduling, not the service.
  await form.getByLabel('CIR (Mbps)').fill('1');
  await form.getByLabel('Max Frame Loss (%)').fill('1');
  await form.getByLabel('Max Mean Frame Delay (ms)').fill('1000');
  await form.getByLabel('Max FDV / FDR (ms)').fill('1000');
}

/** Every mark a result carries, whichever of its steps it belongs to. */
function marksIn(value: unknown): unknown[] {
  if (value === null || typeof value !== 'object') {
    return [];
  }
  return Object.entries(value).flatMap(([key, child]) =>
    key === 'limits' ? Object.values(child as Data) : marksIn(child),
  );
}

/** What each step of a service was sent at, to see how busy the host was. */
function ratesSent(data: unknown): string {
  const steps = Array.isArray(data) ? firstSize(data).steps : undefined;
  return ((steps ?? []) as Data[])
    .map((step) => `${Number(step.offeredRateMbps).toFixed(4)} of ${step.targetRateMbps} Mbps`)
    .join(', ');
}

const RUNS: ModuleRun[] = [
  {
    route: '/tests/servicetest',
    test: 'y1564_config',
    verdict: 'pass',
    limits: 12,
    configure: configureService,
    returned: (data) => (firstSize(data).steps as Data[]).at(-1)?.framesRx,
    timeout: 60_000,
  },
  {
    route: '/tests/servicetest',
    test: 'mef_config',
    verdict: 'pass',
    limits: 12,
    configure: configureService,
    returned: (data) => (firstSize(data).steps as Data[]).at(-1)?.framesRx,
    timeout: 60_000,
  },
  {
    route: '/tests/trafficgen',
    test: 'custom_stream',
    verdict: 'inconclusive',
    configure: (page) =>
      page.getByTestId('trafficgen-config-form').getByLabel('Duration (s)').fill('1'),
    returned: (data) => data.packetsRecv,
    timeout: 30_000,
  },
  {
    route: '/tests/measure',
    test: 'udp_probe',
    verdict: 'inconclusive',
    configure: (page) =>
      page.getByTestId('probe-config-form').getByLabel('Frames to Send').fill('10'),
    returned: (data) => data.framesReceived,
    timeout: 30_000,
  },
  {
    route: '/tests/certify',
    test: 'rfc2889_forwarding',
    verdict: 'pass',
    configure: (page) =>
      page.getByTestId('rfc2889-config-form').getByLabel('Duration (s)').fill('1'),
    returned: (data) => data.framesRx,
    timeout: 60_000,
  },
];

test.describe('a module runs from its page to Results', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  for (const run of RUNS) {
    test(`${run.test} on ${run.route}`, async ({ page }) => {
      test.setTimeout(run.timeout + 60_000);
      await page.goto(run.route);

      const only = testCheckbox(page, run.test);
      await expect(only).toBeEnabled();
      for (const box of await page.getByTestId(/^test-checkbox-/).all()) {
        await box.uncheck();
      }
      await only.check();
      await run.configure(page);

      const suiteId = await startOnBench(page);
      const steps = await runSteps(page, suiteId, run.timeout);

      expect(steps.map((step) => step.testType)).toEqual([run.test]);
      const [step] = steps;
      expect(step?.error ?? '').toBe('');
      expect(Number(run.returned(step?.result?.data as Data))).toBeGreaterThan(0);

      const status = run.verdict === 'pass' ? 'passed' : run.verdict;
      const sent = ratesSent(step?.result?.data);
      if (sent) {
        process.stdout.write(`${run.test}: ${sent}\n`);
      }
      expect(step?.result?.verdict, sent).toBe(run.verdict);
      expect(step?.status).toBe(status);
      await expect(page.getByTestId('run-plan-result-0')).toHaveAttribute('data-status', status);
      expect((await daemonStats(page)).testStatus).toBe('completed');

      // Results keeps the run, by name and with its measurements, across a
      // full page load (#2495).
      await page.goto('/results');
      await expect(page.getByTestId('history-table')).toContainText(run.test);
      const stored = page.getByTestId('history-step');
      await expect(stored).toHaveCount(1);
      await expect(stored).toContainText(run.test);
      await expect(stored).toContainText(run.verdict === 'pass' ? 'Passed' : 'No verdict');

      if (!run.limits) {
        return;
      }
      // A pass is every limit met, and the report of it says so.
      const marks = marksIn(step?.result?.data);
      expect(marks, sent).toEqual(Array(run.limits).fill({ state: 'met' }));
      await page.getByTestId('history-create-report').click();
      const [download] = await Promise.all([
        page.waitForEvent('download'),
        page.getByTestId('run-report-create').click(),
      ]);
      const lines = pdfText(await readFile(await download.path())).split('\n');
      expect(lines).toEqual(expect.arrayContaining(['PASS', 'Pass']));
      for (const doubt of ['FAIL', 'Fail', 'INCONCLUSIVE', 'Inconclusive', 'Not judged']) {
        expect(lines).not.toContain(doubt);
      }
    });
  }
});
