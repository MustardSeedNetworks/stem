import { readFile } from 'node:fs/promises';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * Settings > Daemon against the real daemon (FR-STEM-4): the health checks,
 * the support bundle, and a settings backup downloaded and put back.
 */
test.describe('Settings backup and health', () => {
  test.beforeEach(async ({ page }) => {
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Daemon');
  });

  test('shows the daemon healthy and downloads a support bundle', async ({ page }) => {
    await expect(page.getByTestId('health-auth')).toContainText('OK');
    await expect(page.getByTestId('health-server')).toContainText('OK');
    const [bundle] = await Promise.all([
      page.waitForEvent('download'),
      page.getByTestId('support-bundle-download').click(),
    ]);
    expect(bundle.suggestedFilename()).toMatch(/^stem-support-\d{8}-\d{6}\.tar\.gz$/);
  });

  test('shows the fingerprint of the key that signs reports', async ({ page }) => {
    await expect(page.getByTestId('report-key-fingerprint')).toHaveText(
      /^([0-9A-F]{2}:){31}[0-9A-F]{2}$/,
    );
  });

  test('restores the backup it downloaded', async ({ page }) => {
    const [backup] = await Promise.all([
      page.waitForEvent('download'),
      page.getByTestId('backup-download').click(),
    ]);
    expect(backup.suggestedFilename()).toMatch(/^stem-settings-\d{8}-\d{6}\.json$/);
    const file = await readFile(await backup.path());
    expect(JSON.parse(file.toString())).toMatchObject({ product: 'stem', version: 1 });

    await page.getByTestId('restore-open').click();
    await page
      .getByTestId('restore-file')
      .setInputFiles({ name: 'backup.json', mimeType: 'application/json', buffer: file });
    await page.getByTestId('restore-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('restore-confirm').click();
    await expect(page.getByTestId('restore-done')).toBeVisible();

    await page.getByTestId('restore-reload').click();
    await expect(rail(page, 'rail-settings')).toBeVisible();
  });
});
