import { readFile } from 'node:fs/promises';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { test as base, expect, request as playwrightRequest } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * D-STEM-92 (owner decision 2026-12-09): trusting Stem's certificate is a
 * download the browser's own computer installs, with no sudo on the Stem host,
 * so it works from a remote browser. Settings › Daemon and the sign-in dialog
 * offer a macOS profile and a .crt, each with one sentence of steps.
 */

test('Settings downloads the certificate as a macOS profile and a .crt', async ({ page }) => {
  await skipSetupWizard(page);
  await page.goto('/');
  await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });
  await rail(page, 'rail-settings').click();
  await openSettingsTab(page, 'Daemon');
  const trust = page.getByTestId('settings-drawer').getByTestId('trust-certificate');
  await expect(trust).toContainText('stops warning that the connection is not private');
  await expect(trust).toContainText('System Settings > Privacy & Security > Profiles');
  await expect(trust).toContainText('Trusted Root Certification Authorities');

  const profile = page.waitForEvent('download');
  await trust.getByTestId('trust-certificate-macos').click();
  const profileFile = await profile;
  expect(profileFile.suggestedFilename()).toBe('stem.mobileconfig');
  expect(await readFile(await profileFile.path(), 'utf8')).toContain('com.apple.security.root');

  const crt = page.waitForEvent('download');
  await trust.getByTestId('trust-certificate-crt').click();
  const crtFile = await crt;
  expect(crtFile.suggestedFilename()).toBe('stem.crt');
  expect(await readFile(await crtFile.path(), 'utf8')).toContain('-----BEGIN CERTIFICATE-----');
  await expect(trust.getByTestId('trust-certificate-error')).toHaveCount(0);
});

test('the certificate downloads without signing in', async ({ baseURL }) => {
  // No bearer, no cookie: the warning comes before anyone can sign in.
  const anonymous = await playwrightRequest.newContext({ ignoreHTTPSErrors: true });
  try {
    const response = await anonymous.get(`${baseURL}/api/v1/certificate?format=crt`);
    expect(response.status()).toBe(200);
    expect(response.headers()['content-disposition']).toContain('stem.crt');
    expect(await response.text()).toContain('-----BEGIN CERTIFICATE-----');
  } finally {
    await anonymous.dispose();
  }
});

// The base test: the suite's fixture signs in, and this page is the one shown
// before anyone has.
base.describe('signed out', () => {
  base.use({ storageState: { cookies: [], origins: [] } });

  base('the sign-in dialog offers the download', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByTestId('login-title')).toBeVisible({ timeout: 10000 });
    const offer = page.getByTestId('sign-in-trust-certificate');
    await offer.getByText("Trust Stem's certificate").click();
    const crt = page.waitForEvent('download');
    await offer.getByTestId('trust-certificate-crt').click();
    expect((await crt).suggestedFilename()).toBe('stem.crt');
  });
});
