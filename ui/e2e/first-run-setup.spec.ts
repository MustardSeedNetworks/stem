import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { SetupStatus } from '@mustardseednetworks/auth-ui/firstrun';
import { expect } from '@playwright/test';
import { test } from './fixtures';

import { rail } from './helpers/rail';

/**
 * First-run setup on a fresh, unclaimed daemon: the operator copies the
 * one-time setup code from the host, chooses the administrator name, the
 * password and the update choice in the wizard, is signed in, picks the role,
 * and can sign in again with that password.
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
    const body = (await status.json()) as SetupStatus;
    const { needsSetup } = body;
    // Claimed, the status says nothing else: not even the administrator's name.
    if (!needsSetup) {
      expect(body).toEqual({ needsSetup: false });
    }

    // A browser project that ran earlier against the same daemon (a local run
    // drives both browsers at one daemon, a CI retry reuses it) has claimed it
    // already; the sign-in half still runs.
    if (needsSetup) {
      const code = readFileSync(join(firstRunDataDir, 'setup', 'setup-code'), 'utf8').trim();
      await page.goto('/');
      await expect(page.getByTestId('setup-username')).toHaveValue('admin');
      await page.getByTestId('setup-username').fill(FIRST_RUN_USERNAME);
      await page.getByTestId('setup-password').fill(FIRST_RUN_PASSWORD);
      // A mistyped code is refused at the claim, and the wizard goes back to
      // the code with a message the operator can act on.
      await page.getByTestId('setup-code').fill('not-the-code');
      await page.getByTestId('setup-account-continue').click();
      await expect(page.getByTestId('setup-updates-on')).toBeChecked();
      await page.getByTestId('setup-updates-off').check();
      await page.getByTestId('setup-submit').click();
      await expect(page.getByTestId('setup-wizard')).toContainText('setup code');
      await page.getByTestId('setup-code').fill(code);
      await page.getByTestId('setup-account-continue').click();
      await expect(page.getByTestId('setup-updates-off')).toBeChecked();
      await page.getByTestId('setup-submit').click();

      // Signed in: a second factor is offered, then the approval of the
      // interface Stem tests on, then the role.
      await page.getByTestId('setup-secure-skip').click();
      await page.getByTestId('setup-readiness-continue').click();
      await page.getByTestId('setup-role-test-master').check();
      await page.getByTestId('setup-role-finish').click();
      await expect(rail(page, 'rail-sign-out')).toBeVisible();

      // The update choice the wizard claimed with is the saved mode.
      const update = await page.request.get('/api/v1/update');
      expect(((await update.json()) as { settings: { mode: string } }).settings.mode).toBe('off');
      // The role is the daemon's, so every other browser sees it too.
      const mode = await page.request.get('/api/v1/mode');
      expect(((await mode.json()) as { mode: string }).mode).toBe('test_master');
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
        code: 'not-the-code',
        username: FIRST_RUN_USERNAME,
        password: FIRST_RUN_PASSWORD,
        updates: 'off',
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

  test('shows the host command for the setup code or the recovery trigger', async ({ page }) => {
    // The daemon reports the command for its own platform and account; the
    // browser's platform plays no part. Unclaimed, the wizard shows how to
    // read the setup code; claimed, "Forgot password?" leads to the recovery
    // page, which shows how to ask for a recovery token. The other test may
    // claim the daemon at any moment, so branch on what the page renders, not
    // on an earlier status read.
    await page.goto('/');
    const setupCommand = page.getByTestId('setup-code-step');
    const forgot = page.getByTestId('login-forgot-password');
    await expect(setupCommand.or(forgot)).toBeVisible();

    if (await setupCommand.isVisible()) {
      await expect(setupCommand).toContainText('cat ');
      await expect(setupCommand).toContainText('setup/setup-code');
    } else {
      await forgot.click();
      const command = page.getByTestId('recovery-trigger-step');
      await expect(command).toContainText('touch ');
      await expect(command).toContainText('recovery/recover');
    }
  });
});
