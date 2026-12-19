import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { STUB_INTERFACE, stubInterfaces } from './helpers/daemon';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * MEF Full Test reaches the daemon as a test it knows (#1708).
 *
 * The drawer offered it as `mef_full`, and the daemon calls the full suite
 * `mef`, so every run that included it failed with "Unknown or unsupported
 * test type" before any other check. The Go test
 * `TestUIOfferedTestsStartARun` holds every offered id to the run plan; this
 * drives the operator's path against the real daemon.
 *
 * The E2E daemon is deliberately unlicensed and MEF is Pro, so a known test
 * type is refused by the licence gate (422, naming `mef`). An unknown one is
 * refused earlier, as a 400. The licence refusal is the proof the daemon
 * recognised the test. The licence *read* is stubbed Professional so the page's
 * picker is live; the daemon's own answer is still the unlicensed one.
 */

const START_ENDPOINT = '**/api/v1/test/start';

test('MEF Full Test starts a run the daemon recognises', async ({ page }) => {
  await skipSetupWizard(page);
  await stubInterfaces(page);
  await stubLicence(page, PRO_FEATURES);
  await useRole(page, 'test_master');
  await page.goto('/tests/servicetest');
  await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });

  // The RFC 2544 defaults stay ticked on the Benchmark page; this page's Run
  // starts only what is ticked here.
  await testCheckbox(page, 'mef').check();

  const iface = page.getByTestId('interface-select');
  await expect(iface.locator(`option[value="${STUB_INTERFACE.name}"]`)).toHaveCount(1);
  await iface.selectOption(STUB_INTERFACE.name);
  await page.getByTestId('peer-input').fill('192.0.2.20');

  const start = page.getByTestId('start-test-button');
  await expect(start).toBeEnabled();
  const answer = page.waitForResponse(START_ENDPOINT);
  await start.click();
  const response = await answer;

  const sent = response.request().postDataJSON() as { tests?: Array<{ testType: string }> };
  expect((sent.tests ?? []).map((step) => step.testType)).toEqual(['mef']);

  expect(response.status()).toBe(422);
  const body = (await response.json()) as { code: string; message: string; hint: string };
  expect(body.code).toBe('precondition');
  expect(body.message).toContain('The mef test needs a Pro license');
  expect(body.hint).toContain('stem license');
});
