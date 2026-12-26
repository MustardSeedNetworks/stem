import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';

/** The header switcher lists the other Mustard Seed apps running on this host. */

async function openWithSiblings(page: Page, siblings: unknown[]): Promise<void> {
  await page.route('**/api/v1/fleet/siblings', (route) => route.fulfill({ json: { siblings } }));
  await skipSetupWizard(page);
  await useRole(page, 'test_master');
  await page.goto('/');
  await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });
}

test.describe('the app switcher', () => {
  test('links a running sibling on this host', async ({ page }) => {
    await openWithSiblings(page, [
      { product: 'seed', displayName: 'Seed', port: 8443, version: 'v1.0.0' },
    ]);
    // The rail draws what an earlier page load heard, so that no button moves.
    await expect
      .poll(() => page.evaluate(() => localStorage.getItem('msn-fleet-siblings')))
      .toContain('seed');
    await page.reload();

    await rail(page, 'rail-apps').click();
    const seed = page.getByTestId('rail-apps-seed');
    await expect(seed).toBeVisible();
    const href = await seed.getAttribute('href');
    expect(href?.endsWith(`://${new URL(page.url()).hostname}:8443/`)).toBe(true);
    await expect(seed).toHaveAttribute('target', '_blank');
  });

  test('draws nothing when no sibling runs', async ({ page }) => {
    await openWithSiblings(page, []);

    await expect(rail(page, 'rail-help')).toBeVisible();
    await expect(rail(page, 'rail-apps')).toHaveCount(0);
  });
});
