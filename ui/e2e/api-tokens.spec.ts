import { expect, request } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { NO_BENCH, NO_BENCH_REASON } from './helpers/bench';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * An API token from the page to a script and back. It needs a licensed daemon,
 * which only the bench has.
 */
test.describe('API tokens', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test('a token made on the page works for a script until it is revoked', async ({
    page,
    baseURL,
  }) => {
    await page.goto('/results');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Account');
    await page.getByTestId('token-create').click();
    await page.getByTestId('token-name').fill('nightly');
    await page.getByTestId('token-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('create-token-confirm').click();
    const secret = ((await page.getByTestId('token-secret').textContent()) ?? '').trim();
    expect(secret).toMatch(/^stem_pat_/);
    await page.getByTestId('token-done').click();
    await expect(page.getByText(secret)).toHaveCount(0);

    const script = await request.newContext({
      baseURL,
      ignoreHTTPSErrors: true,
      storageState: { cookies: [], origins: [] },
      extraHTTPHeaders: { Authorization: `Bearer ${secret}` },
    });
    expect((await script.get('/api/v1/runs')).status()).toBe(200);
    expect((await script.post('/api/v1/test/start', { data: {} })).status()).toBe(403);
    expect((await script.get('/api/v1/tokens')).status()).toBe(403);

    const row = page.getByTestId(/^token-row-/).filter({ hasText: 'nightly' });
    await row.getByRole('button').click();
    await page
      .getByRole('dialog', { name: /nightly/ })
      .getByRole('button', { name: 'Revoke' })
      .click();
    await expect(row).toHaveCount(0);
    expect((await script.get('/api/v1/runs')).status()).toBe(401);
    await script.dispose();
  });
});
