import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard } from './helpers/auth';
import { rail } from './helpers/rail';
import { type StemRole, useRole } from './helpers/role';
import { openSettingsTab } from './helpers/settings';

/**
 * The rail per role and the Settings tabs (owner decision 2026-11-30,
 * stem#2178).
 *
 * A stem runs in one role at a time, so the rail offers only that role's
 * pages: a Test Master gets the Tests group with Results directly under it,
 * a Reflector gets the Reflector page and Results. `/` lands on the first
 * page the rail offers. Account configuration lives in Settings, not in a
 * one-item rail group.
 *
 * The role is seeded in the browser rather than switched on the daemon: the
 * daemon is shared by every worker, and role-chip-backend.spec.ts owns the
 * real switch.
 */

const TEST_PAGES = ['benchmark', 'servicetest', 'trafficgen', 'measure', 'certify'] as const;

const navItem = (page: Page, path: string) =>
  page.getByTestId('desktop-sidebar').getByTestId(`nav${path.replaceAll('/', '-')}`);

async function openAs(page: Page, role: StemRole): Promise<void> {
  await skipSetupWizard(page);
  await useRole(page, role);
  await page.goto('/');
  await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });
}

test.describe('the rail follows the role', () => {
  test('a Test Master gets the Tests group and Results, and lands on the first test', async ({
    page,
  }) => {
    await openAs(page, 'test_master');

    await expect(page).toHaveURL(/\/tests\/benchmark$/);
    await expect(
      page.getByTestId('desktop-sidebar').getByText('Tests', { exact: true }),
    ).toBeVisible();
    for (const slug of TEST_PAGES) {
      await expect(navItem(page, `/tests/${slug}`)).toBeVisible();
    }
    await expect(navItem(page, '/results')).toBeVisible();
    await expect(navItem(page, '/reflector')).toHaveCount(0);
    await expect(page.getByTestId('page-header-eyebrow')).toHaveText('Tests');
  });

  test('a Reflector gets the Reflector page and Results, and no Tests group', async ({ page }) => {
    await openAs(page, 'reflector');

    await expect(page).toHaveURL(/\/reflector$/);
    await expect(navItem(page, '/reflector')).toBeVisible();
    await expect(navItem(page, '/results')).toBeVisible();
    for (const slug of TEST_PAGES) {
      await expect(navItem(page, `/tests/${slug}`)).toHaveCount(0);
    }
    await expect(
      page.getByTestId('desktop-sidebar').getByText('Tests', { exact: true }),
    ).toHaveCount(0);
  });

  test('the account page is gone from the rail and the router', async ({ page }) => {
    await openAs(page, 'test_master');
    await expect(navItem(page, '/account/security')).toHaveCount(0);

    await page.goto('/account/security');
    await expect(page.getByTestId('page-header-title')).toHaveText('Page not found', {
      timeout: 10000,
    });
  });
});

test.describe('Settings tabs', () => {
  test.beforeEach(async ({ page }) => {
    await openAs(page, 'test_master');
    await rail(page, 'rail-settings').click();
    await expect(page.getByTestId('settings-drawer')).toBeVisible();
  });

  test('are General, License & updates, Account and Daemon, in that order', async ({ page }) => {
    await expect(page.getByTestId('settings-drawer').getByRole('tab')).toHaveText([
      'General',
      'License & updates',
      'Account',
      'Daemon',
    ]);
  });

  test('keep the update toggle with the licence', async ({ page }) => {
    await expect(page.getByTestId('settings-update-section')).toHaveCount(0);
    await openSettingsTab(page, 'License & updates');
    await expect(page.getByTestId('settings-update-section')).toBeVisible();
  });

  test('hold two-factor and passkeys under Account', async ({ page }) => {
    await openSettingsTab(page, 'Account');
    await expect(page.getByTestId('account-section')).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId('passkey-count')).toBeVisible();
  });

  test('name the daemon build under Daemon', async ({ page }) => {
    const build = (await (await page.request.get('/__version')).json()) as { version: string };
    await openSettingsTab(page, 'Daemon');
    await expect(page.getByTestId('daemon-version')).toHaveText(build.version);
    await expect(page.getByTestId('daemon-uptime')).toHaveText(/^\d{2,}:\d{2}:\d{2}$/);
  });
});
