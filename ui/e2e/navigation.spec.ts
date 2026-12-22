import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';
import { openSettingsTab } from './helpers/settings';

/**
 * The Settings tabs that read values only the daemon has. The rail each role
 * gets, and where `/` lands, are src/App.test.tsx.
 */
test.describe('Settings tabs', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });
    await rail(page, 'rail-settings').click();
    await expect(page.getByTestId('settings-drawer')).toBeVisible();
  });

  // Tab order, labels and the update toggle's placement are asserted in
  // SettingsDrawer.i18n.test.tsx; these two read values only the daemon has.
  test('hold two-factor and passkeys under Account', async ({ page }) => {
    await openSettingsTab(page, 'Account');
    await expect(page.getByTestId('account-section')).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId('passkey-list')).toBeVisible();
    await expect(page.getByTestId('totp-status')).toBeVisible();
  });

  test('name the daemon build under Daemon', async ({ page }) => {
    const build = (await (await page.request.get('/__version')).json()) as { version: string };
    await openSettingsTab(page, 'Daemon');
    await expect(page.getByTestId('daemon-version')).toHaveText(build.version);
    await expect(page.getByTestId('daemon-uptime')).toHaveText(/^\d{2,}:\d{2}:\d{2}$/);
  });
});
