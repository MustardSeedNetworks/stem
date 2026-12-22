import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';

/**
 * What a theme looks like once the built stylesheet applies it. Toggling it
 * from the rail is src/App.test.tsx.
 */
test.describe('Theme', () => {
  // The app writes the `dark` class itself when it mounts, so the test changes
  // the OS setting the app follows and waits, rather than set the class and
  // race that write.
  test('applies a different background color in dark mode than in light mode', async ({ page }) => {
    await skipSetupWizard(page);
    await page.addInitScript(() => window.localStorage.removeItem('stem-theme'));
    await page.emulateMedia({ colorScheme: 'light' });
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 20000 });

    const html = page.locator('html');
    const body = page.locator('body');
    await expect(html).toHaveCSS('color-scheme', 'light');
    const lightBg = await body.evaluate((el: HTMLElement) => getComputedStyle(el).backgroundColor);

    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(html).toHaveCSS('color-scheme', 'dark');
    // The theme tokens are not hard-coded here: the MSN brand token map
    // (msn-docs-internal) is the source of truth and may evolve.
    await expect(body).not.toHaveCSS('background-color', lightBg);
  });
});

/**
 * A fresh profile follows the OS (fleet decision 2026-09-15, UI-STEM-4). The
 * 2026-09-15 audit saw dark regardless of `prefers-color-scheme`, because the
 * unset preference resolved to 'dark' and index.html shipped `class="dark"`.
 * Each scheme gets its own test so both directions are proved: a hard-coded
 * default of either value fails one of them.
 */
for (const scheme of ['light', 'dark'] as const) {
  test.describe(`a fresh profile with the OS set to ${scheme}`, () => {
    test.use({ colorScheme: scheme });

    test.beforeEach(async ({ page }) => {
      await skipSetupWizard(page);
      await page.addInitScript(() => window.localStorage.removeItem('stem-theme'));
    });

    test(`opens in ${scheme}`, async ({ page }) => {
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      await expect(page.getByTestId('page-header-title')).toBeVisible({ timeout: 20000 });

      const isDark = await page.evaluate(() => document.documentElement.classList.contains('dark'));
      expect(isDark).toBe(scheme === 'dark');
      // Native controls (a <select>, scrollbars) take their face from
      // color-scheme, not the theme tokens (UI-FLEET-9, stem#1631).
      await expect(page.locator('html')).toHaveCSS('color-scheme', scheme);
    });
  });
}
