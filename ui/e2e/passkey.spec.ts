import { expect, type Locator, type Page } from '@playwright/test';
import { test } from './fixtures';
import { loginViaUI } from './helpers/auth';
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

async function readPasskeyCount(count: Locator): Promise<number> {
  await expect(count).toHaveText(/Registered passkeys: \d+/);
  return Number((await count.textContent())?.match(/\d+/)?.[0]);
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
    const count = page.getByTestId('passkey-count');
    const initialCount = await readPasskeyCount(count);
    await page.getByRole('button', { name: 'Add a passkey' }).click();
    await expect(page.getByText('Passkey registered.')).toBeVisible();
    await expect(count).toHaveText(`Registered passkeys: ${initialCount + 1}`);

    await page.getByTestId('settings-drawer-close').click();
    await rail(page, 'rail-sign-out').click();
    await page.getByTestId('passkey-login').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });
});
