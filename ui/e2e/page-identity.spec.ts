/**
 * page-identity.spec.ts — every route names itself (UI-STEM-4, stem#1260).
 *
 * `document.title` read "Stem | Mustard Seed Networks" on every route, so two
 * tabs or two bookmarks could not be told apart, and five of the six test
 * modules wore no eyebrow above their title. The title is asserted per route
 * because a single shared value is exactly the defect.
 */

import { expect } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard } from './helpers/auth';

/** Every `pageRegistry` route, with the tab title it must carry. */
const TITLES: Record<string, string> = {
  '/reflector': 'Reflector · Stem',
  '/tests/benchmark': 'Throughput (RFC 2544) · Stem',
  '/tests/servicetest': 'Service activation (Y.1564) · Stem',
  '/tests/trafficgen': 'Traffic generator · Stem',
  '/tests/measure': 'OAM (Y.1731) · Stem',
  '/tests/certify': 'Compliance (RFC 2889 / 6349 / TSN) · Stem',
  '/results': 'Results · Stem',
};

/** The kicker is the page's rail group, and empty for a page with none. */
const KICKERS: Record<string, string> = {
  '/reflector': '',
  '/tests/benchmark': 'Tests',
  '/tests/servicetest': 'Tests',
  '/tests/trafficgen': 'Tests',
  '/tests/measure': 'Tests',
  '/tests/certify': 'Tests',
  '/results': '',
};

test.describe('each route names itself', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  for (const [route, title] of Object.entries(TITLES)) {
    test(`${route} titles the tab and wears its kicker`, async ({ page }) => {
      await page.goto(route, { waitUntil: 'domcontentloaded' });
      await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 20000 });
      await expect(page).toHaveTitle(title);

      await expect(page.getByTestId('page-header-eyebrow')).toHaveText(KICKERS[route] ?? '');
      // The title is the nav label, and the trail names the page it ends on.
      await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText(
        await page.getByTestId('page-header-title').innerText(),
      );
    });
  }

  test('the title follows client-side navigation', async ({ page }) => {
    await page.goto('/reflector', { waitUntil: 'domcontentloaded' });
    await expect(page).toHaveTitle(TITLES['/reflector']);

    await page.getByTestId('desktop-sidebar').getByTestId('nav-results').click();
    await expect(page).toHaveTitle(TITLES['/results']);
  });
});
