import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Locator } from '@playwright/test';
import { test } from './fixtures';
import { STUB_INTERFACE, stubInterfaces, stubStatus } from './helpers/daemon';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * The two-way test from its picker to its figures, on a phone and on a desktop. The start
 * request and the result are stubbed: a trial needs a paired reflector on another computer.
 */

/** What one direction did at mbps with 512-byte frames for 30 seconds. */
const direction = (mbps: number, changes: Record<string, unknown> = {}) => {
  const frames = Math.round((mbps * 1e6 * 30) / (512 * 8));
  return {
    seconds: 60,
    mbps,
    sentMbps: mbps,
    deliveredMbps: mbps,
    sent: frames,
    notSent: 0,
    received: frames,
    lost: 0,
    lossPct: 0,
    receiverDropped: 0,
    delayGrowthMs: 0,
    ...changes,
  };
};

const RESULT = {
  testType: 'two_way_throughput',
  module: 'certify',
  status: 'error',
  verdict: 'fail',
  steps: [
    {
      testType: 'two_way_throughput',
      module: 'certify',
      status: 'failed',
      result: {
        verdict: 'fail',
        data: {
          up: {
            asked: direction(40, {
              deliveredMbps: 20,
              received: 146_485,
              lost: 146_484,
              lossPct: 50,
              receiverDropped: null,
            }),
            held: direction(20),
          },
          down: {
            asked: direction(100, {
              sentMbps: 99.8,
              deliveredMbps: 99.8,
              sent: 731_188,
              notSent: 1234,
              received: 731_188,
            }),
            held: direction(100),
          },
          sharedCapacity: true,
          repeated: 0,
          noticedPct: 0.2,
        },
      },
    },
  ],
};

for (const width of [390, 1280]) {
  test(`the two-way test runs with a rate for each direction at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await skipSetupWizard(page);
    await stubLicence(page, PRO_FEATURES);
    await stubInterfaces(page);
    let status = 'idle';
    await stubStatus(page, () => status, 'two_way_throughput');
    await page.route('**/api/v1/test/result', (route) => route.fulfill({ json: RESULT }));
    await page.route('**/api/v1/test/start', async (route) => {
      status = 'running';
      await route.fulfill({ json: { status: 'started' } });
    });
    await useRole(page, 'test_master');

    await page.goto('/tests/certify');
    await expect(testCheckbox(page, 'two_way_throughput')).toBeEnabled();
    for (const box of await page.getByTestId(/^test-checkbox-/).all()) {
      await box.uncheck();
    }
    await testCheckbox(page, 'two_way_throughput').check();
    await expect(page.getByTestId('peer-pairing')).toBeVisible();

    const form = page.getByTestId('two-way-config-form');
    await form.getByLabel('Rate to the reflector (Mbps)').fill('40');
    await form.getByLabel('Rate from the reflector (Mbps)').fill('100');
    await form.getByLabel('Allowed loss to the reflector (%)').fill('0.5');
    await form.getByLabel('Allowed loss from the reflector (%)').fill('0.1');
    await form.getByLabel('Frame size').selectOption('512');
    await form.getByLabel('Duration of each trial (s)').fill('30');

    await page.getByTestId('interface-select').selectOption(STUB_INTERFACE.name);
    await page.getByTestId('peer-input').fill('192.0.2.20');
    const start = page.getByTestId('start-test-button');
    await expect(start).toBeEnabled();
    const request = page.waitForRequest('**/api/v1/test/start');
    await start.click();
    expect((await request).postDataJSON().tests).toEqual([
      {
        testType: 'two_way_throughput',
        config: {
          twoWay: {
            upMbps: 40,
            downMbps: 100,
            maxLossUpPct: 0.5,
            maxLossDownPct: 0.1,
            frameSize: 512,
            duration: 30,
          },
        },
      },
    ]);

    await expect(page.getByTestId('stop-test-button')).toBeVisible();
    status = 'error';
    const asked = page.getByTestId('two-way-asked');
    const up = asked.getByRole('region', { name: 'To the reflector' });
    const down = asked.getByRole('region', { name: 'From the reflector' });
    const targetRate = (way: Locator) =>
      way.locator('div', { hasText: 'Target rate' }).locator('dd');
    await expect(targetRate(up)).toHaveText(/^40\s*Mbps$/);
    await expect(targetRate(down)).toHaveText(/^100\s*Mbps$/);
    await expect(down.locator('div', { hasText: 'not sent' })).toContainText('1,234');
    await expect(up.locator('div', { hasText: 'dropped itself' })).toContainText('Not known');
    const held = page.getByTestId('two-way-held').getByRole('region', { name: 'To the reflector' });
    await expect(targetRate(held)).toHaveText(/^20\s*Mbps$/);
    await expect(page.getByTestId('run-plan-result-0')).toContainText(
      'Two-Way Throughput, Paired Reflector',
    );
    // Every figure can be read without scrolling sideways.
    const figures = page.getByTestId('test-results').locator('dd');
    await expect(figures).toHaveCount(40);
    for (const box of await Promise.all((await figures.all()).map((one) => one.boundingBox()))) {
      expect(box?.x).toBeGreaterThanOrEqual(0);
      expect((box?.x ?? 0) + (box?.width ?? width)).toBeLessThanOrEqual(width);
    }

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });
}
