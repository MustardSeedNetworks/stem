import { type APIRequestContext, expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * Restart Stem from Settings > Daemon (D-STEM-93), against a real daemon:
 * the password step-up, the graceful re-exec, the wait for a new startedAt,
 * then sign-in. A wrong password is refused on the dialog and the operator
 * stays signed in.
 *
 * Restarting ends every session, so it runs on a daemon of its own
 * (scripts/run-e2e.sh and the E2E job in ci.yml start it beside the suite's,
 * claimed for the run): E2E_RESTART_URL is where it listens and
 * E2E_RESTART_PASSWORD its administrator password. Both
 * browser projects would restart the same daemon, so it runs in Chromium.
 */
const restartURL = process.env.E2E_RESTART_URL ?? '';
const password = process.env.E2E_RESTART_PASSWORD ?? '';

test.use({ baseURL: restartURL, storageState: { cookies: [], origins: [] } });

async function startedAt(request: APIRequestContext): Promise<string> {
  const body = (await (await request.get('/__version')).json()) as { startedAt?: string };
  return body.startedAt ?? '';
}

test.describe('Restart Stem', () => {
  test.skip(restartURL === '' || password === '', 'no restart daemon was started for this run');
  test.skip(({ browserName }) => browserName !== 'chromium', 'one daemon serves both projects');

  test('a wrong password is refused in place; the right one restarts Stem', async ({ page }) => {
    await page.goto('/');
    await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
    await page.getByTestId('login-password').fill(password);
    await page.getByTestId('login-submit').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Daemon');
    await page.getByTestId('restart-stem-open').click();
    const dialog = page.getByTestId('restart-stem-dialog');
    await expect(dialog.getByTestId('restart-stem-warning')).toContainText('signed out');

    await dialog.getByTestId('restart-stem-password').fill('not-the-password');
    await dialog.getByTestId('restart-stem-confirm').click();
    await expect(dialog.getByTestId('restart-stem-error')).toContainText('password is not correct');
    await expect(rail(page, 'rail-sign-out')).toBeVisible();

    const before = await startedAt(page.request);
    expect(before).not.toBe('');
    await dialog.getByTestId('restart-stem-password').fill(password);
    await dialog.getByTestId('restart-stem-confirm').click();

    await expect(page.getByTestId('login-title')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('login-notice')).toContainText('Stem restarted');
    expect(await startedAt(page.request)).not.toBe(before);

    await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
    await page.getByTestId('login-password').fill(password);
    await page.getByTestId('login-submit').click();
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });
});
