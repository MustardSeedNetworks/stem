import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { expect } from '@playwright/test';
import { test } from './fixtures';

import { rail } from './helpers/rail';

/**
 * First-run setup on a fresh, unclaimed daemon: the operator copies the
 * one-time setup code from the host, chooses the administrator name and
 * password in the wizard, is signed in, and can sign in again with that password.
 *
 * It needs a daemon of its own, started unclaimed beside the suite's
 * (scripts/run-e2e.sh and the E2E job in ci.yml): E2E_FIRSTRUN_URL is where it
 * listens and E2E_FIRSTRUN_DATA_DIR its data directory, where the setup code is.
 */
const firstRunURL = process.env.E2E_FIRSTRUN_URL ?? '';
const firstRunDataDir = process.env.E2E_FIRSTRUN_DATA_DIR ?? '';
const FIRST_RUN_PASSWORD = 'quartz-meadow-falcon-lantern-58';
const FIRST_RUN_USERNAME = 'netops';

test.use({ baseURL: firstRunURL, storageState: { cookies: [], origins: [] } });

test.describe('First-run setup', () => {
  test.skip(
    firstRunURL === '' || firstRunDataDir === '',
    'no unclaimed daemon was started for this run',
  );

  test('claims the daemon with the setup code, then signs in', async ({ page }) => {
    const status = await page.request.get('/api/v1/setup/status');
    expect(status.ok()).toBe(true);
    const { needsSetup } = (await status.json()) as { needsSetup: boolean };

    // A browser project that ran earlier against the same daemon (a local run
    // drives both browsers at one daemon, a CI retry reuses it) has claimed it
    // already; the sign-in half still runs.
    if (needsSetup) {
      const code = readFileSync(join(firstRunDataDir, 'setup', 'setup-code'), 'utf8').trim();
      await page.goto('/');
      await expect(page.getByTestId('setup-username')).toHaveValue('admin');
      await page.getByTestId('setup-username').fill(FIRST_RUN_USERNAME);
      await page.getByTestId('setup-password').fill(FIRST_RUN_PASSWORD);
      await page.getByTestId('setup-confirm-password').fill(FIRST_RUN_PASSWORD);
      // A mistyped code is refused with a message the operator can act on.
      await page.getByTestId('setup-token').fill('not-the-code');
      await page.getByTestId('setup-submit').click();
      await expect(page.getByRole('alert')).toContainText('setup code');
      await page.getByTestId('setup-token').fill(code);
      await page.getByTestId('setup-submit').click();
      await expect(rail(page, 'rail-sign-out')).toBeVisible();
      await rail(page, 'rail-sign-out').click();
    } else {
      await page.goto('/');
    }

    await expect(page.getByTestId('login-title')).toBeVisible();
    await page.getByTestId('login-username').fill(FIRST_RUN_USERNAME);
    await page.getByTestId('login-password').fill(FIRST_RUN_PASSWORD);
    await page.getByTestId('login-submit').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });

  test('refuses a wrong setup code without claiming the daemon', async ({ page }) => {
    const response = await page.request.post('/api/v1/setup/complete', {
      data: {
        username: FIRST_RUN_USERNAME,
        setupToken: 'not-the-code',
        password: FIRST_RUN_PASSWORD,
      },
    });
    // 403 permission_denied while unclaimed (wrong code), 409 conflict once
    // claimed (already set up): a guessed code never claims it either way, and
    // each says what to do next.
    const body = (await response.json()) as { code: string; hint: string };
    const expected: Record<number, string> = { 403: 'permission_denied', 409: 'conflict' };
    expect(expected[response.status()], `status ${response.status()}`).toBe(body.code);
    expect(body.hint).not.toBe('');
  });
});
