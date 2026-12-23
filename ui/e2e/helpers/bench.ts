import { expect, type Page } from '@playwright/test';
import type { RunPlanStep, Stats } from '../../src/types/generated/stats';

/**
 * The bench scripts/run-e2e-dataplane.sh builds: a licensed test master with a
 * dataplane, and a second stem reflecting at the far end of a veth pair. The
 * suite's own daemon has neither, so a spec that runs a test for real is
 * skipped unless these are set.
 */
export const BENCH = {
  iface: process.env.STEM_E2E_RUN_PLAN_INTERFACE ?? '',
  peer: process.env.STEM_E2E_RUN_PLAN_PEER ?? '',
  /** The same reflector, under its second address. */
  peer2: process.env.STEM_E2E_RUN_PLAN_PEER2 ?? '',
  /** The code that pairs a device with that reflector. */
  pairingCode: process.env.STEM_E2E_PAIRING_CODE ?? '',
};

export const NO_BENCH = !BENCH.iface || !BENCH.peer;
export const NO_BENCH_REASON = 'needs the two-daemon bench: ./scripts/run-e2e-dataplane.sh';

const ENDED = ['completed', 'error', 'cancelled', 'stopped'];

export async function daemonStats(page: Page): Promise<Stats> {
  const response = await page.request.get('/api/v1/stats');
  return (await response.json()) as Stats;
}

/**
 * Point the page's run controls at the bench's peer, start its tests, and
 * return the run's id.
 */
export async function startOnBench(page: Page): Promise<string> {
  await page.getByTestId('interface-select').selectOption(BENCH.iface);
  await page.getByTestId('peer-input').fill(BENCH.peer);
  const start = page.getByTestId('start-test-button');
  await expect(start).toBeEnabled();
  const answered = page.waitForResponse((r) => r.url().endsWith('/api/v1/test/start'));
  await start.click();
  const response = await answered;
  expect(response.status(), await response.text()).toBe(200);
  return ((await response.json()) as { suiteId: string }).suiteId;
}

/** Wait for the daemon to end the run `suiteId` and return its steps. */
export async function runSteps(
  page: Page,
  suiteId: string,
  timeout: number,
): Promise<RunPlanStep[]> {
  let stats: Stats | undefined;
  await expect
    .poll(
      async () => {
        stats = await daemonStats(page);
        return stats.suiteId === suiteId && ENDED.includes(stats.testStatus);
      },
      { timeout },
    )
    .toBe(true);
  return stats?.steps ?? [];
}
