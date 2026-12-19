/**
 * page-identity.spec.ts — every route names itself (UI-STEM-4, stem#1260).
 *
 * `document.title` read "Stem | Mustard Seed Networks" on every route, so two
 * tabs or two bookmarks could not be told apart. Each route's label is
 * asserted in pageRegistry.test.tsx, the `<label> · Stem` format in
 * @mustardseednetworks/ui-shared's documentTitle.test.ts, and the kicker and
 * breadcrumb in their own unit tests. What only the built app shows is the shell writing the title on
 * every navigation, so the tab changes when the route does.
 */

import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { useRole } from './helpers/role';

test('the tab title follows client-side navigation', async ({ page }) => {
  await skipSetupWizard(page);
  await useRole(page, 'test_master');
  await page.goto('/reflector', { waitUntil: 'domcontentloaded' });
  await expect(page).toHaveTitle('Reflector · Stem');

  await page.getByTestId('desktop-sidebar').getByTestId('nav-results').click();
  await expect(page).toHaveTitle('Results · Stem');

  await page.getByTestId('desktop-sidebar').getByTestId('nav-tests-benchmark').click();
  await expect(page).toHaveTitle('Throughput (RFC 2544) · Stem');
});
