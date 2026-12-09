import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard } from './helpers/auth';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * A test is picked, configured and run on its own module page (stem#2177).
 *
 * Settings no longer holds a Tests tab, so the module page is the only place a
 * test is chosen. The selection is one list across the pages, which makes the
 * page-scoping the claim worth driving: Run on one page must start only what
 * is ticked there, with the configuration edited there, and none of what is
 * ticked on another page.
 *
 * The licence read is stubbed Professional so the pickers are live, and the
 * start request is intercepted, so the daemon's licence decides nothing here.
 * The interface list is stubbed for the rate-limiter reason
 * rfc2544-subtest-selection.spec.ts gives.
 */

const START_ENDPOINT = '**/api/v1/test/start';
const INTERFACES_ENDPOINT = '**/api/v1/interfaces';

const STUB_INTERFACE = {
  name: 'e2e0',
  mac: '02:00:00:00:00:01',
  speed: 10000,
  duplex: 'full',
  state: 'up',
  driver: 'e2e',
  physical: true,
  xdp: false,
  score: 90,
  mtu: 1500,
  ipv4: '192.0.2.10',
  ipv6: '',
  usable: true,
};

interface StartBody {
  tests?: Array<{ testType: string; config?: Record<string, Record<string, unknown>> }>;
}

async function runFromThisPage(page: Page): Promise<StartBody> {
  const iface = page.getByTestId('interface-select');
  await expect(iface.locator(`option[value="${STUB_INTERFACE.name}"]`)).toHaveCount(1);
  await iface.selectOption(STUB_INTERFACE.name);
  await page.getByTestId('peer-input').fill('192.0.2.20');

  const start = page.getByTestId('start-test-button');
  await expect(start).toBeEnabled();
  const request = page.waitForRequest(
    (req) => req.url().endsWith('/api/v1/test/start') && req.method() === 'POST',
  );
  await start.click();
  return (await request).postDataJSON() as StartBody;
}

test.describe('configure and run a test from its module page', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await stubLicence(page, PRO_FEATURES);
    await page.route(INTERFACES_ENDPOINT, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify([STUB_INTERFACE]),
      });
    });
    await page.route(START_ENDPOINT, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ status: 'started' }),
      });
    });
    await useRole(page, 'test_master');
  });

  test('a page with nothing of its own ticked offers its picker and blocks Run', async ({
    page,
  }) => {
    await page.goto('/tests/measure');
    await expect(page.getByTestId('test-picker-y1731')).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId('y1731-config-form')).toHaveCount(0);
    await expect(page.getByTestId('run-none-selected')).toBeVisible();
    await expect(page.getByTestId('start-test-button')).toBeDisabled();

    await testCheckbox(page, 'y1731_delay').check();
    await expect(page.getByTestId('y1731-config-form')).toBeVisible();
    await expect(page.getByTestId('run-none-selected')).toHaveCount(0);
  });

  test('Run starts this page’s tests with this page’s config, and nothing ticked elsewhere', async ({
    page,
  }) => {
    // Benchmark: keep throughput only and change its duration.
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });
    for (const id of ['rfc2544_latency', 'rfc2544_frame_loss', 'rfc2544_back_to_back']) {
      await testCheckbox(page, id).uncheck();
    }
    const duration = page.getByTestId('rfc2544-config-form').getByLabel('Duration per Test (s)');
    await duration.fill('7');
    await duration.blur();

    // OAM: tick one test and run from here. Client-side navigation keeps the
    // selection, as moving between rail pages does.
    await page.getByTestId('desktop-sidebar').getByTestId('nav-tests-measure').click();
    await expect(page.getByTestId('test-picker-y1731')).toBeVisible({ timeout: 10000 });
    await testCheckbox(page, 'y1731_delay').check();

    const fromOam = await runFromThisPage(page);
    expect((fromOam.tests ?? []).map((step) => step.testType)).toEqual(['y1731_delay']);
    expect(fromOam.tests?.[0]?.config?.y1731).toBeTruthy();

    // Back on Benchmark, Run starts the throughput test with the edited config.
    await page.getByTestId('desktop-sidebar').getByTestId('nav-tests-benchmark').click();
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });
    await expect(testCheckbox(page, 'rfc2544_throughput')).toBeChecked();

    const fromBenchmark = await runFromThisPage(page);
    expect((fromBenchmark.tests ?? []).map((step) => step.testType)).toEqual([
      'rfc2544_throughput',
    ]);
    expect(fromBenchmark.tests?.[0]?.config?.rfc2544?.duration).toBe(7);
  });
});
