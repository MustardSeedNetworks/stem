import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';

/** The header switcher lists the other Mustard Seed apps running on this host. */

const SIBLINGS = '**/api/v1/fleet/siblings';

test.describe('the app switcher', () => {
  // The browser has heard of no app yet, and the pointer rests on a page link of the
  // expanded rail when the answer comes.
  test('links a running sibling on the first page load', async ({ page }) => {
    const pointed = Promise.withResolvers<void>();
    await page.route(SIBLINGS, async (route) => {
      await pointed.promise;
      await route.fulfill({
        json: {
          siblings: [{ product: 'seed', displayName: 'Seed', port: 8443, version: 'v1.0.0' }],
        },
      });
    });
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 10000 });
    await rail(page, 'nav-item-tests/measure').hover();
    pointed.resolve();

    await rail(page, 'rail-apps').click();
    const seed = page.getByTestId('rail-apps-seed');
    await expect(seed).toBeVisible();
    const href = await seed.getAttribute('href');
    expect(href?.endsWith(`://${new URL(page.url()).hostname}:8443/`)).toBe(true);
    await expect(seed).toHaveAttribute('target', '_blank');
  });

  test('draws nothing when no sibling runs', async ({ page }) => {
    await page.route(SIBLINGS, (route) => route.fulfill({ json: { siblings: [] } }));
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    const answered = page.waitForResponse(SIBLINGS);
    await page.goto('/');
    await answered;

    await expect(rail(page, 'rail-help')).toBeVisible();
    await expect(rail(page, 'rail-apps')).toHaveCount(0);
  });
});
