import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { loginViaUI, TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

test.use({ storageState: { cookies: [], origins: [] } });

async function addVirtualAuthenticator(page: Page): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}

test.describe('Passkeys', () => {
  test('enrolls and signs in with a virtual authenticator', async ({ browserName, page }) => {
    test.skip(browserName !== 'chromium', 'CDP virtual authenticators are Chromium-only');
    await page.setExtraHTTPHeaders({ 'X-Forwarded-For': '198.51.100.82' });
    await addVirtualAuthenticator(page);
    await loginViaUI(page);
    // Two-factor and passkeys live on the Settings drawer's Account tab.
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Account');
    const rows = page.getByTestId('passkey-list').locator('li[data-testid^="passkey-row-"]');
    const initialCount = await rows.count();
    // Adding a factor asks the password again (step-up).
    await page.getByTestId('passkey-add').click();
    await page.getByTestId('passkey-name').fill('E2E key');
    await page.getByTestId('account-current-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('account-confirm').click();
    await expect(page.getByTestId('account-success')).toHaveText('Passkey added.');
    await expect(rows).toHaveCount(initialCount + 1);
    await expect(page.getByTestId('passkey-list')).toContainText('E2E key');

    await page.getByTestId('settings-drawer-close').click();
    await rail(page, 'rail-sign-out').click();
    await page.getByTestId('passkey-login').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });
});
