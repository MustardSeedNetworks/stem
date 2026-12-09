import { expect } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * Automatic update toggle — against the real daemon, nothing stubbed
 * (STM-21 acceptance: the Settings toggle round-trips). A fresh daemon reads
 * off; turning it on survives a reload, which only the file the daemon wrote
 * can explain; the test turns it off again so the shared daemon is left as it
 * was found.
 *
 * One daemon, and so one opt-in file, serves both browser projects in
 * parallel: two copies of this test would flip each other's switch. It runs
 * in Chromium only; the switch's rendering is covered by UpdateSection.test.
 */

test.describe('Automatic update toggle', () => {
  test.skip(
    ({ browserName }) => browserName !== 'chromium',
    'the opt-in is one file on the shared daemon',
  );

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('round-trips through the daemon', async ({ page }) => {
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    const toggle = section.getByRole('switch', { name: 'Automatic updates' });

    await expect(toggle).toHaveAttribute('aria-checked', 'false');
    await expect(section.getByTestId('settings-update-source')).toHaveText('github');

    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith('/api/v1/update/settings') &&
        response.request().method() === 'POST',
    );
    await toggle.click();
    expect((await saved).status()).toBe(200);
    await expect(toggle).toHaveAttribute('aria-checked', 'true');

    await page.reload();
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(toggle).toHaveAttribute('aria-checked', 'true');

    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-checked', 'false');
    await page.reload();
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(toggle).toHaveAttribute('aria-checked', 'false');
  });
});

/**
 * A failed save says why and what to do, beside the switch, and the switch
 * does not claim a state the daemon did not keep.
 *
 * The daemon cannot be made to fail this write from a browser (its data
 * directory is private to the run), so the POST is answered with the body the
 * daemon writes for an unwritable settings file: storageError's permission
 * refusal through apierr.Write (internal/api/errors.go).
 */
test.describe('Automatic update toggle, failed save', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('shows the reason, the next step and the request ID', async ({ page }) => {
    const refusal = {
      code: 'permission_denied',
      message: 'The service cannot access /var/lib/stem/update-settings.json: permission denied.',
      hint: 'Give the service account write access to it; check with `ls -l /var/lib/stem/update-settings.json`.',
      requestId: 'E2EUPDATESAVE01',
    };
    // The other spec in this file flips the real switch on the shared daemon,
    // so the GET is pinned too: this test starts from "off" whatever that one
    // is doing.
    await page.route('**/api/v1/update/settings', async (route) => {
      if (route.request().method() !== 'POST') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ automatic: false, source: 'github' }),
        });
        return;
      }
      await route.fulfill({
        status: 403,
        contentType: 'application/json; charset=utf-8',
        headers: { 'X-Request-ID': refusal.requestId },
        body: JSON.stringify(refusal),
      });
    });

    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    const toggle = section.getByRole('switch', { name: 'Automatic updates' });
    await expect(toggle).toHaveAttribute('aria-checked', 'false');

    await toggle.click();

    const error = page.getByTestId('settings-update-error');
    await expect(error.getByTestId('action-error')).toContainText(refusal.message);
    await expect(error.getByTestId('action-error-hint')).toContainText('write access');
    await expect(error.getByTestId('action-error-request-id')).toContainText(refusal.requestId);
    await expect(toggle).toHaveAttribute('aria-checked', 'false');
  });
});
