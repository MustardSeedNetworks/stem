import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';

/**
 * A tab opened before an update still names the previous build's page files,
 * which the daemon no longer has. Opening a page there reloads the tab once,
 * onto the current build; if the file still will not load, the page says Stem
 * was updated and offers a reload.
 */

const RESULTS_FILE = /\/assets\/HistoryPage-[^/]+\.js$/;
const GONE = { status: 404, contentType: 'text/plain', body: '404 page not found' };

async function openResults(page: Page): Promise<void> {
  await skipSetupWizard(page);
  await useRole(page, 'test_master');
  await page.goto('/');
  await expect(page.getByTestId('page-header-title')).toBeVisible();
  await rail(page, 'nav-item-results').click();
  await expect(page).toHaveURL(/\/results$/);
}

test('a page file missing once reloads into the page', async ({ page }) => {
  let refused = 0;
  await page.route(RESULTS_FILE, async (route) => {
    if (refused === 0) {
      refused++;
      await route.fulfill(GONE);
      return;
    }
    await route.fallback();
  });

  await openResults(page);

  // The daemon keeps the runs, and other specs may have left some.
  await expect(page.getByTestId('empty-state').or(page.getByTestId('history-scope'))).toBeVisible();
  await expect(page.getByTestId('page-load-error')).toHaveCount(0);
  expect(refused).toBe(1);
});

test('a page file that stays missing says Stem was updated', async ({ page }) => {
  await page.route(RESULTS_FILE, (route) => route.fulfill(GONE));

  await openResults(page);

  await expect(page.getByTestId('page-load-error')).toContainText('Stem was updated');
  await expect(page.getByTestId('page-load-reload')).toBeVisible();
  // The rest of the app stays up.
  await expect(rail(page, 'nav-item-results')).toBeVisible();
});
