import { expect, type Locator, type Page } from '@playwright/test';
import { TEST_CREDENTIALS } from './auth';

/** Pairs the device in row, on the Devices page, by a reflector's code. */
export async function pair(page: Page, row: Locator, code: string): Promise<void> {
  await row.getByTestId(/^device-pair-/).click();
  await page.getByTestId('pair-device-code').fill(code);
  await page.getByTestId('pair-device-password').fill(TEST_CREDENTIALS.password);
  await page.getByTestId('pair-device-confirm').click();
  await expect(page.getByTestId('pair-device-dialog')).toHaveCount(0);
}
