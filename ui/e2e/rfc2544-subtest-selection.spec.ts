import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { STUB_INTERFACE, stubInterfaces } from './helpers/daemon';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * RFC 2544 sub-test selection, on the Benchmark page that runs them.
 *
 * #637 covered the run journey — role, interface, start, assert the request
 * body — but stopped before the operator's actual first step: choosing which
 * sub-tests to run. `RFC2544ConfigForm` returns null unless a `rfc2544_*` test
 * is selected, so that choice controls whether the form exists at all.
 *
 * The default selection is the four `rfc2544_*` entries in `test-store.ts`.
 * The licence read is stubbed Professional so the picker is live rather than
 * the Free preview; the run request is intercepted, so the daemon's licence
 * never decides anything here.
 */

const START_ENDPOINT = '**/api/v1/test/start';

const DEFAULT_SELECTION = [
  'rfc2544_throughput',
  'rfc2544_latency',
  'rfc2544_frame_loss',
  'rfc2544_back_to_back',
] as const;

test.describe('RFC 2544 sub-test selection', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await stubInterfaces(page);
    await stubLicence(page, PRO_FEATURES);
    await useRole(page, 'test_master');
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });
    await expect(testCheckbox(page, 'rfc2544_throughput')).toBeChecked();
  });

  test('unchecking every rfc2544 test removes the config form, and re-checking one brings it back', async ({
    page,
  }) => {
    for (const id of DEFAULT_SELECTION) {
      await testCheckbox(page, id).uncheck();
    }

    // hasRFC2544Tests is the guard; with nothing selected the form must not
    // merely be hidden, it must not render.
    await expect(page.getByTestId('rfc2544-config-form')).toHaveCount(0);

    await testCheckbox(page, 'rfc2544_throughput').check();
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible();
  });

  test('the surviving selection is what reaches the start request', async ({ page }) => {
    // Reduce six-ish defaults to exactly one, so the assertion below cannot
    // pass by accident on a request that ignored the form.
    for (const id of DEFAULT_SELECTION) {
      if (id !== 'rfc2544_latency') {
        await testCheckbox(page, id).uncheck();
      }
    }
    await expect(testCheckbox(page, 'rfc2544_latency')).toBeChecked();

    let startBody: unknown = null;
    await page.route(START_ENDPOINT, async (route) => {
      startBody = route.request().postDataJSON();
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ status: 'started' }),
      });
    });

    const iface = page.getByTestId('interface-select');
    await expect(iface.locator(`option[value="${STUB_INTERFACE.name}"]`)).toHaveCount(1);
    await iface.selectOption(STUB_INTERFACE.name);
    await page.getByTestId('peer-input').fill('192.0.2.20');

    const start = page.getByTestId('start-test-button');
    await expect(start).toBeEnabled();
    await start.click();

    await expect
      .poll(() => startBody, { timeout: 10000, message: 'no start request was sent' })
      .not.toBeNull();

    const body = startBody as {
      tests?: Array<{ testType: string; config?: unknown }>;
      interface?: string;
      peer?: string;
      peerPort?: number;
    };
    expect(body.interface).toBe(STUB_INTERFACE.name);
    expect(body.peer).toBe('192.0.2.20');
    expect(body.peerPort).toBe(3842);
    expect((body.tests ?? []).map((step) => step.testType)).toEqual(['rfc2544_latency']);
    expect(body.tests?.[0]?.config).toBeTruthy();
  });

  // The daemon refuses IMIX on a test that cannot measure it, so the mix must
  // reach throughput and latency and stay off the burst and sweep tests the
  // same selection runs beside them.
  test('an IMIX stream reaches throughput and latency and no other step', async ({ page }) => {
    let startBody: unknown = null;
    await page.route(START_ENDPOINT, async (route) => {
      startBody = route.request().postDataJSON();
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ status: 'started' }),
      });
    });

    await page.getByTestId('imix-toggle').check();
    await expect(page.getByTestId('imix-mean')).toContainText('353.83');
    await expect(page.getByTestId('imix-summary')).toContainText('64:7, 570:4, 1518:1');

    await page.getByTestId('interface-select').selectOption(STUB_INTERFACE.name);
    await page.getByTestId('peer-input').fill('192.0.2.20');
    await page.getByTestId('start-test-button').click();
    await expect
      .poll(() => startBody, { timeout: 10000, message: 'no start request was sent' })
      .not.toBeNull();

    const steps =
      (
        startBody as {
          tests?: Array<{ testType: string; config?: { rfc2544?: { imix?: unknown } } }>;
        }
      ).tests ?? [];
    const carriers = steps
      .filter((step) => step.config?.rfc2544?.imix !== undefined)
      .map((step) => step.testType);
    expect(carriers).toEqual(['rfc2544_throughput', 'rfc2544_latency']);
    for (const step of steps.filter((s) => carriers.includes(s.testType))) {
      expect(step.config?.rfc2544?.imix).toEqual([
        { size: 64, weight: 7 },
        { size: 570, weight: 4 },
        { size: 1518, weight: 1 },
      ]);
    }
    expect(steps.map((step) => step.testType)).toEqual([...DEFAULT_SELECTION]);
  });

  // With an IMIX set, no fixed size is needed: throughput and latency run the
  // mix alone. Frame loss cannot take a mix, so ticking it keeps Run off until
  // a fixed size is back.
  test('runs the IMIX alone once every fixed size is unticked', async ({ page }) => {
    let startBody: unknown = null;
    await page.route(START_ENDPOINT, async (route) => {
      startBody = route.request().postDataJSON();
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ status: 'started' }),
      });
    });

    await testCheckbox(page, 'rfc2544_back_to_back').uncheck();
    await page.getByTestId('imix-toggle').check();
    for (const size of [64, 128, 256, 512, 1024, 1280, 1518]) {
      await page.getByTestId(`rfc2544-frame-size-${size}`).uncheck();
    }
    await page.getByTestId('interface-select').selectOption(STUB_INTERFACE.name);
    await page.getByTestId('peer-input').fill('192.0.2.20');

    const start = page.getByTestId('start-test-button');
    await expect(start).toBeDisabled();
    await expect(page.getByTestId('run-blocked-reason')).toContainText('Tick a frame size to run');

    await testCheckbox(page, 'rfc2544_frame_loss').uncheck();
    await expect(start).toBeEnabled();
    await start.click();
    await expect
      .poll(() => startBody, { timeout: 10000, message: 'no start request was sent' })
      .not.toBeNull();

    const steps =
      (
        startBody as {
          tests?: Array<{
            testType: string;
            config?: { rfc2544?: { frameSizes?: number[]; imix?: unknown } };
          }>;
        }
      ).tests ?? [];
    expect(steps.map((step) => step.testType)).toEqual(['rfc2544_throughput', 'rfc2544_latency']);
    for (const step of steps) {
      expect(step.config?.rfc2544?.frameSizes).toEqual([]);
      expect(step.config?.rfc2544?.imix).toHaveLength(3);
    }
  });
});
