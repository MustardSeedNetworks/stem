import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * A paid license near its end and past it (D-STEM-168). Only the production
 * key signs a license this daemon accepts, so its answer is stubbed with what
 * internal/api's TestAPaidLicenseTerm pins the daemon to.
 */

const DAY = 24 * 60 * 60 * 1000;

async function stubLicense(page: Page, body: Record<string, unknown>): Promise<void> {
  await page.route('**/api/v1/license', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        isTrialMode: false,
        tier: 2,
        tierName: 'Professional',
        trialAvailable: false,
        licenseKey: '…abcd',
        deviceHash: 'abcdef0123456789',
        ...body,
      }),
    }),
  );
}

test.describe('the end of a license', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  for (const [term, days] of [
    ['ending', 30],
    ['last_days', 7],
  ] as const) {
    test(`warns on every page ${days} days before`, async ({ page }) => {
      await stubLicense(page, {
        activated: true,
        term,
        daysRemaining: days,
        expiresAt: new Date(Date.now() + days * DAY).toISOString(),
        features: ['reflector', 'rfc2544'],
      });
      for (const path of ['/reflector', '/tests/benchmark', '/results']) {
        await page.goto(path);
        const notice = page.getByTestId('license-notice');
        await expect(notice).toContainText(`in ${days} days`, { timeout: 10000 });
        await expect(notice).toContainText('To renew, contact Mustard Seed Networks');
      }
    });
  }

  test('an expired license is renewed, not replaced by a trial', async ({ page }) => {
    await stubLicense(page, {
      activated: false,
      term: 'expired',
      daysRemaining: 0,
      expiresAt: new Date(Date.now() - DAY).toISOString(),
      features: ['reflector'],
    });
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('license-notice')).toContainText('Your license expired on', {
      timeout: 10000,
    });
    const pitch = page.getByTestId('module-gate-pitch');
    await expect(pitch).toContainText('To renew, contact Mustard Seed Networks');
    await expect(pitch).not.toContainText('trial');

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const drawer = page.getByTestId('settings-drawer');
    await expect(drawer.getByText('Expired', { exact: true })).toBeVisible();
    await expect(drawer.getByTestId('license-term')).toContainText('Your saved results stay.');
    await expect(drawer.getByPlaceholder('MSN1.<payload>.<signature>')).toBeVisible();
    await expect(drawer.getByRole('button', { name: /trial/i })).toHaveCount(0);
  });
});
