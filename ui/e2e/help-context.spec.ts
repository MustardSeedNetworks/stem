import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * What help needs a real browser for: where the drawer lands on the screen, and
 * a tooltip answering hover as well as focus. Which topic each route opens, and
 * where focus returns, are src/App.test.tsx.
 */
for (const width of [390, 1440]) {
  test(`the help drawer stays inside a ${width}px screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    // The longest copy the drawer holds.
    await page.addInitScript(() => localStorage.setItem('stem-language', 'es'));
    await page.goto('/tests/benchmark');
    await page.getByTestId('page-header-help-button').click();
    const drawer = page.getByTestId('help-drawer');
    await expect(drawer).toContainText('Validar equipos antes de instalarlos');
    await expect
      .poll(async () => {
        const box = await drawer.boundingBox();
        return box !== null && box.x >= 0 && box.x + box.width <= width;
      })
      .toBe(true);
  });
}

test('Spanish form help works on keyboard focus, hover and Escape', async ({ page }) => {
  await skipSetupWizard(page);
  await useRole(page, 'test_master');
  // This drives the real form, so the module must not be behind its licence
  // gate: the gate renders an inert preview, which by design answers neither
  // focus nor hover (UI-STEM-15).
  await stubLicence(page, PRO_FEATURES);
  await page.addInitScript(() => localStorage.setItem('stem-language', 'es'));
  await page.goto('/tests/measure');
  await testCheckbox(page, 'y1731_delay').check();
  const help = page.getByTestId('y1731-config-form').getByTestId('help-icon').first();
  await help.focus();
  const id = await help.getAttribute('aria-describedby');
  expect(id).toBeTruthy();
  const tooltip = page.locator(`[id="${id}"]`);
  await expect(tooltip).toBeVisible();
  await expect(tooltip).toContainText(/etiqueta VLAN IEEE 802\.1Q/i);
  await page.keyboard.press('Escape');
  await expect(tooltip).not.toBeVisible();
  await page.getByTestId('page-header-help-button').focus();
  await help.hover();
  await expect(tooltip).toBeVisible();
  await tooltip.hover();
  await expect(tooltip).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(tooltip).not.toBeVisible();
  await expect(page.getByTestId('page-header-help-button')).toBeFocused();
});
