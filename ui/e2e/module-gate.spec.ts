/**
 * module-gate.spec.ts — a Pro module on Free says so before the run
 * (UI-STEM-15, stem#1283).
 *
 * A Free stem could configure a whole RFC 2544 run and only learn the module
 * was not included when Start came back refused. The module now renders its pitch
 * above the form, and the form below it is the preview: real, readable, inert.
 *
 * The suite's daemon runs unlicensed and its activation state is the run
 * directory's HOME (scripts/run-e2e.sh), so Free is the daemon's own answer.
 * Professional is driven by intercepting `/api/v1/license` with the payload
 * the Go handler produces — the same shape `LicenseStatus` generates the TS
 * type from, so a DTO change breaks the build rather than the assertion.
 */

import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';

/**
 * The module routes the licence prices, and what each pitch must name. Every
 * module page's body is its test pickers (and a form once a test is ticked),
 * so on Free each one is an inert preview under the pitch.
 */
const GATED_MODULES = [
  { path: '/tests/benchmark', pitch: 'Throughput (RFC 2544) is a Professional module' },
  { path: '/tests/certify', pitch: 'Compliance (RFC 2889 / 6349 / TSN) is a Professional module' },
] as const;

test.describe('a Pro module on Free', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  for (const { path, pitch } of GATED_MODULES) {
    test(`${path} pitches the module before the run`, async ({ page }) => {
      // No stub: the suite's own unlicensed daemon answers.
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 20000 });

      await expect(page.getByTestId('module-gate-pitch')).toContainText(pitch, { timeout: 10000 });
      await expect(page.getByText('stem license trial')).toBeVisible();

      // The pickers are still there — they are what an operator reads to
      // decide whether to buy the module — and they are not empty.
      const preview = page.locator('[data-testid="module-gate"] [inert]');
      await expect(preview).toBeVisible();
      await expect(preview).toHaveText(/\S/);
    });

    test(`${path} leaves the form unfillable but in the accessibility tree`, async ({ page }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      await expect(page.getByTestId('module-gate')).toBeVisible({ timeout: 20000 });

      const preview = page.locator('[data-testid="module-gate"] [inert]');
      // Readable: aria-hidden would take the whole pitch-worthy form away from
      // a screen reader, which is the opposite of the point.
      await expect(preview).not.toHaveAttribute('aria-hidden', 'true');
      await expect(preview).toHaveAttribute('aria-describedby', /module-gate-pitch/);

      // Unfillable: `inert` is what enforces it, and tabIndex would not show it.
      const focusable = await preview.locator('input, select, button, textarea').evaluateAll(
        (nodes) =>
          nodes.filter((node) => {
            (node as HTMLElement).focus();
            return document.activeElement === node;
          }).length,
      );
      expect(focusable).toBe(0);
    });

    test(`${path} is unchanged on Professional`, async ({ page }) => {
      await stubLicence(page, PRO_FEATURES);
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 20000 });

      await expect(page.getByTestId('module-gate')).toHaveCount(0);
    });
  }

  test('the daemon refusal is the backstop, with its reason and next step', async ({ page }) => {
    // The UI gate explains; the server decides. Start stays live on Free — a
    // stale or unreachable licence read must never block a paying operator —
    // and the daemon's own refusal (422 precondition, ADR-0006) stops the run.
    await page.goto('/tests/benchmark', { waitUntil: 'domcontentloaded' });
    await expect(page.getByTestId('module-gate')).toBeVisible({ timeout: 20000 });

    const iface = page.getByTestId('interface-select');
    const value = await iface.locator('option').nth(1).getAttribute('value');
    expect(value, 'daemon reported no interfaces to select').toBeTruthy();
    await iface.selectOption(value as string);
    await page.getByTestId('peer-input').fill('192.0.2.10');

    const start = page.getByTestId('start-test-button');
    await expect(start).toBeEnabled();
    const refused = page.waitForResponse((response) =>
      response.url().endsWith('/api/v1/test/start'),
    );
    await start.click();
    expect((await refused).status()).toBe(422);

    // What happened, why and the command that unlocks it, beside Start and
    // persistent, with the request ID of the daemon's log line.
    const error = page.getByTestId('test-start-error');
    await expect(error.getByTestId('action-error')).toContainText('needs a Pro license', {
      timeout: 10000,
    });
    await expect(error.getByTestId('action-error-hint')).toContainText('stem license --trial');
    await expect(error.getByTestId('action-error-request-id')).not.toBeEmpty();
  });
});
