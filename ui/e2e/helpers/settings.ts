import type { Locator, Page } from '@playwright/test';

/** Opens a tab of the Settings drawer by its visible name. */
export async function openSettingsTab(page: Page, name: string): Promise<void> {
  await page.getByTestId('settings-drawer').getByRole('tab', { name }).click();
}

/**
 * A test's checkbox in its module page's picker. Tests are picked on the page
 * that runs them, so there is exactly one checkbox per test id.
 */
export function testCheckbox(page: Page, id: string): Locator {
  return page.getByTestId(`test-checkbox-${id}`);
}
