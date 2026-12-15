import { expect } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard, TEST_CREDENTIALS } from './helpers/auth';
import { useRole } from './helpers/role';

/**
 * Interface approval (D-STEM-95). The suite daemon approves every host
 * interface (scripts/e2e-approve-interfaces.sh), so this spec reports the
 * first one as unapproved until the browser has sent its approval. Everything
 * the approval sends is real: the step-up, the approval route and the
 * daemon's answer ("present", since the file already holds it).
 */
test.describe('interface approval', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  test('choosing an unapproved interface asks for the password once and selects it', async ({
    page,
  }) => {
    let approved = false;
    let target = '';
    await page.route('**/api/v1/interfaces', async (route) => {
      const response = await route.fetch();
      const list = (await response.json()) as { name: string; approved: boolean }[];
      target = list[0]?.name ?? '';
      await route.fulfill({
        response,
        json: list.map((iface, i) => (i === 0 ? { ...iface, approved } : iface)),
      });
    });
    await page.route('**/api/v1/interfaces/approvals', async (route) => {
      const response = await route.fetch();
      if (response.ok()) approved = true;
      await route.fulfill({ response });
    });

    await page.goto('/tests/benchmark');
    const select = page.getByTestId('interface-select');
    await expect(select).toBeVisible({ timeout: 10000 });
    expect(target, 'daemon reported no interfaces').not.toBe('');
    const option = select.locator(`option[value="${target}"]`);
    await expect(option).toContainText('needs administrator approval');

    await select.selectOption(target);
    const dialog = page.getByTestId('approve-interface-dialog');
    await expect(dialog).toBeVisible();

    await page.getByTestId('approve-interface-password').fill('not-the-password');
    await page.getByTestId('approve-interface-confirm').click();
    await expect(page.getByTestId('approve-interface-error')).toBeVisible();
    expect(approved).toBe(false);

    await page.getByTestId('approve-interface-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('approve-interface-confirm').click();
    await expect(dialog).toBeHidden();
    expect(approved).toBe(true);
    await expect(select).toHaveValue(target);
    await expect(option).not.toContainText('needs administrator approval');
  });
});
