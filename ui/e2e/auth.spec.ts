import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';

// Opt out of the suite-wide authenticated storageState (from
// e2e/global-setup.ts) so the spec starts unauthenticated — it exercises the
// real form.
test.use({ storageState: { cookies: [], origins: [] } });

/**
 * The daemon lets one client address hold two password hashes at once and
 * refuses a third with 429 (internal/auth/lockout.go, MaxVerifiesPerClient).
 * Run in parallel, these tests and the other browser project's copy of them
 * all signed in from ::1 together and tripped that cap, so "should logout"
 * timed out waiting for a shell that never loaded.
 *
 * The cap stays as it is. The spec runs serially on one page, signs in once
 * and signs out of that same session, and each browser project presents its
 * own client address — the daemon trusts X-Forwarded-For from loopback, as
 * passkey.spec.ts already relies on — so no address ever holds two hashes.
 */
const CLIENT_ADDRESS: Record<string, string> = {
  chromium: '198.51.100.91',
  webkit: '198.51.100.92',
};

test.describe.configure({ mode: 'serial' });

test.describe('Authentication', () => {
  let page: Page;

  test.beforeAll(async ({ browser, browserName }, testInfo) => {
    const { baseURL, ignoreHTTPSErrors } = testInfo.project.use;
    page = await browser.newPage({
      ...(baseURL ? { baseURL } : {}),
      ignoreHTTPSErrors: ignoreHTTPSErrors ?? false,
      storageState: { cookies: [], origins: [] },
      extraHTTPHeaders: {
        'X-Forwarded-For': CLIENT_ADDRESS[browserName] ?? '198.51.100.99',
      },
    });
    await skipSetupWizard(page);
  });

  test.afterAll(async () => {
    await page.close();
  });

  test('should show login page', async () => {
    await page.goto('/');
    await expect(page.getByTestId('login-title')).toBeVisible();
  });

  test('should show error for invalid credentials', async () => {
    await page.goto('/');
    await page.getByTestId('login-username').fill('invalid');
    await page.getByTestId('login-password').fill('wrongpassword');
    // SignIn shows one sentence for every refusal; the request ID of the log
    // line travels in the response body, where support reads it.
    const refusal = page.waitForResponse(
      (r) => r.url().endsWith('/api/v1/auth/login') && r.request().method() === 'POST',
    );
    await page.getByTestId('login-submit').click();
    const response = await refusal;
    expect(response.status()).toBe(401);
    const body = (await response.json()) as { code?: string; requestId?: string };
    expect(body.code).toBe('unauthenticated');
    expect(body.requestId).toMatch(/\S/);
    await expect(page.getByTestId('login-error')).toHaveText(
      'The username or password is wrong. Repeated failures lock sign-in for a while.',
    );
  });

  test('carries the request ID on a refused second-factor step', async () => {
    // A daemon refusal outside the password check: an mfa token the daemon
    // never issued. Its body names the log line's request ID, as every
    // apierr refusal does.
    const response = await page.request.post('/api/v1/auth/login/totp', {
      data: { mfaToken: 'not-issued', code: '000000' },
    });
    expect(response.status()).toBe(401);
    const body = (await response.json()) as { code?: string; requestId?: string };
    expect(body.code).toBe('unauthenticated');
    expect(body.requestId).toMatch(/\S/);
  });

  test('should login with valid credentials', async () => {
    await page.goto('/');
    await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
    await page.getByTestId('login-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('login-submit').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });

  test('should logout successfully', async () => {
    // The session the previous test signed in to.
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
    await rail(page, 'rail-sign-out').click();
    await expect(page.getByTestId('login-title')).toBeVisible();
  });
});
