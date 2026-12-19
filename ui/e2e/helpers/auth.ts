import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import type { Page } from '@playwright/test';

/**
 * stem's E2E credentials and UI sign-in. The fleet plumbing
 * (AUTH_STORAGE_STATE, skipSetupWizard, loginViaApi) is ui-shared e2e/auth.
 *
 * Auth state for the suite is restored from a real login performed once in
 * e2e/global-setup.ts (see #238) and reused via playwright.config.ts
 * use.storageState. Specs exercising the auth flow itself opt back into a
 * clean context with:
 *
 *   test.use({ storageState: { cookies: [], origins: [] } });
 */

/**
 * The suite daemon is claimed before it starts with `stem setup
 * --password-stdin`, using a password generated for the run
 * (scripts/e2e-daemon.sh, the E2E job in ci.yml), which reaches the suite as
 * E2E_ADMIN_PASSWORD. Nothing in the tree is a usable credential.
 */
export const TEST_CREDENTIALS = {
  username: 'admin',
  password: process.env.E2E_ADMIN_PASSWORD ?? '',
} as const;

/**
 * Drive the real login form. Reserve for specs that genuinely test the
 * auth flow end-to-end (auth.spec.ts). Other specs should use
 * skipSetupWizard() + the global storageState to avoid the
 * rate-limit cliff.
 */
export async function loginViaUI(
  page: Page,
  creds: { username: string; password: string } = TEST_CREDENTIALS,
): Promise<void> {
  await skipSetupWizard(page);
  await page.goto('/');
  await page.getByLabel(/username/i).fill(creds.username);
  await page.getByLabel(/password/i).fill(creds.password);
  await page.getByTestId('login-submit').click();
  await page.getByRole('button', { name: /logout/i }).waitFor({ state: 'visible' });
}
