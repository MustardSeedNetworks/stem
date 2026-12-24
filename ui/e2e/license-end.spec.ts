import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { test as ownDaemonTest } from './helpers/own-daemon';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * A paid license near its end and past it (D-STEM-168). Only the production
 * key signs a license the suite's daemon accepts, so its answer is stubbed
 * with what internal/api's TestAPaidLicenseTerm pins the daemon to. The last
 * test stubs nothing: it runs scripts/build-license-e2e.sh's build and license.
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
    await expect(drawer.getByTestId('license-term')).toContainText(
      'but a PDF report of them needs a license.',
    );
    await expect(drawer.getByPlaceholder('MSN1.<payload>.<signature>')).toBeVisible();
    await expect(drawer.getByRole('button', { name: /trial/i })).toHaveCount(0);
  });
});

const BUILD = resolve(import.meta.dirname, '../../bin/license-e2e');

ownDaemonTest.describe('a license in its last days on a real daemon', () => {
  // scripts/run-e2e-dataplane.sh builds it, so there a missing one is a failure.
  ownDaemonTest.skip(
    !(process.env.STEM_E2E_REFLECTOR === '1' || existsSync(`${BUILD}/key`)),
    'scripts/build-license-e2e.sh has not run',
  );
  ownDaemonTest.use({ daemonEnv: { E2E_STEM: `${BUILD}/stem` } });

  ownDaemonTest('works, and warns on every page', async ({ page, daemon, playwright }) => {
    const signIn = async (): Promise<void> => {
      await page.goto('/');
      await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
      await page.getByTestId('login-password').fill(daemon.password);
      await page.getByTestId('login-submit').click();
      await expect(rail(page, 'rail-sign-out')).toBeVisible();
    };
    const notice = page.getByTestId('license-notice');
    await signIn();
    await expect(notice).toHaveCount(0);

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const drawer = page.getByTestId('settings-drawer');
    await drawer
      .getByPlaceholder('MSN1.<payload>.<signature>')
      .fill(readFileSync(`${BUILD}/key`, 'utf8'));
    await drawer.getByRole('button', { name: 'Activate License' }).click();
    await expect(drawer.getByText('Licensed', { exact: true })).toBeVisible();
    await expect(drawer.getByTestId('license-term')).toContainText('in 7 days');

    // The daemon reads the license back from its file.
    await daemon.restart(playwright.request);
    await signIn();
    for (const path of ['/reflector', '/tests/benchmark', '/results']) {
      await page.goto(path);
      await expect(notice).toContainText('in 7 days');
      await expect(notice).toContainText('To renew, contact Mustard Seed Networks');
    }
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('peer-input')).toBeVisible();
    await expect(page.getByTestId('module-gate')).toHaveCount(0);
  });
});
