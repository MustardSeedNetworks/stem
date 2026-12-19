import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * Settings > Updates — against the real daemon, nothing stubbed (STM-21
 * acceptance: the opt-in round-trips). A fresh daemon reads both opt-ins off;
 * turning checking on survives a reload, which only the file the daemon wrote
 * can explain; the test turns it off again so the shared daemon is left as it
 * was found. Nothing presses Check now, so the run makes no update request.
 *
 * One daemon, and so one opt-in file, serves both browser projects in
 * parallel: two copies of this test would flip each other's switch. It runs
 * in Chromium only; the switch's rendering is covered by UpdateSection.test.
 */

test.describe('Update checking toggle', () => {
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
    const toggle = section.getByRole('switch', { name: 'Check for updates' });

    await expect(toggle).toHaveAttribute('aria-checked', 'false');
    await expect(
      section.getByRole('switch', { name: 'Install updates automatically' }),
    ).toBeDisabled();
    await expect(section.getByTestId('settings-update-source')).toHaveText('github');

    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith('/api/v1/update/settings') && response.request().method() === 'PUT',
    );
    await toggle.click();
    expect((await saved).status()).toBe(200);
    await expect(toggle).toHaveAttribute('aria-checked', 'true');
    await expect(section.getByTestId('settings-update-availability')).toContainText(
      'Not checked yet.',
    );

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
const offState = {
  settings: { check: false, automatic: false, source: 'github' },
  availability: null,
  lastAttempt: null,
  requestPending: false,
  runActive: false,
};

test.describe('Update checking toggle, failed save', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('shows the reason, the next step and the request ID', async ({ page }) => {
    const refusal = {
      code: 'permission_denied',
      message: 'The service cannot access /var/lib/stem/update.json: permission denied.',
      hint: 'Give the service account write access to it; check with `ls -l /var/lib/stem/update.json`.',
      requestId: 'E2EUPDATESAVE01',
    };
    // The other spec in this file flips the real switch on the shared daemon,
    // so the GET is pinned too: this test starts from "off" whatever that one
    // is doing.
    await page.route('**/api/v1/update', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(offState),
      });
    });
    await page.route('**/api/v1/update/settings', async (route) => {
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
    const toggle = section.getByRole('switch', { name: 'Check for updates' });
    await expect(toggle).toHaveAttribute('aria-checked', 'false');

    await toggle.click();

    const error = page.getByTestId('settings-update-error');
    await expect(error.getByTestId('action-error')).toContainText(refusal.message);
    await expect(error.getByTestId('action-error-hint')).toContainText('write access');
    await expect(error.getByTestId('action-error-request-id')).toContainText(refusal.requestId);
    await expect(toggle).toHaveAttribute('aria-checked', 'false');
  });
});

/**
 * Install: a newer release found by a check shows its version with an
 * Install button; Install asks for the password and sends the step-up token.
 * The daemon cannot be made to find a release from a browser, so the update
 * routes are answered with what it writes; the step-up is the real daemon's.
 */
test.describe('Install a newer release', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('confirms with the password and shows the waiting install', async ({ page }) => {
    const available = {
      ...offState,
      settings: { check: true, automatic: false, source: 'github' },
      availability: {
        checkedAt: '2026-12-16T12:00:00Z',
        running: '0.45.1',
        latest: '0.46.0',
        available: true,
        notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
      },
    };
    let stepUpToken: string | null = null;
    await page.route('**/api/v1/update', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(available),
      });
    });
    await page.route('**/api/v1/update/install', async (route) => {
      stepUpToken = route.request().headers()['x-stem-step-up'] ?? null;
      await route.fulfill({
        status: 202,
        contentType: 'application/json',
        body: JSON.stringify({ ...available, requestPending: true }),
      });
    });

    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    await expect(section).toContainText('Version 0.46.0 is available.');

    await section.getByTestId('settings-update-install').click();
    await page.getByTestId('settings-update-install-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('settings-update-install-confirm').click();

    await expect(section.getByTestId('settings-update-pending')).toContainText(
      'The install is starting',
    );
    expect(stepUpToken).not.toBeNull();
  });
});
