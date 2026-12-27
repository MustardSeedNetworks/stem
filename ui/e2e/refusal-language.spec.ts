import { setLanguage } from '@mustardseednetworks/ui-shared/e2e/languageLayout';
import { expect } from '@playwright/test';
import { TEST_CREDENTIALS } from './helpers/auth';
import { test } from './helpers/own-daemon';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/** What the daemon refuses, in the language of the page (D-STEM-198). */
test('a Spanish page shows a refusal of the daemon in Spanish', async ({ page, daemon }) => {
  await setLanguage(page, 'stem-language', 'es');
  await page.goto('/');
  await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
  await page.getByTestId('login-password').fill(daemon.password);
  await page.getByTestId('login-submit').click();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();

  await rail(page, 'rail-settings').click();
  await openSettingsTab(page, 'Daemon');
  await page.getByTestId('restart-stem-open').click();
  await page.getByTestId('restart-stem-password').fill('not-the-password');
  const refusal = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/step-up'));
  await page.getByTestId('restart-stem-confirm').click();
  const { message } = (await (await refusal).json()) as { message: string };

  const error = page.getByTestId('restart-stem-error');
  await expect(error).toContainText('Esa contraseña no es correcta.');
  await expect(error).toContainText('5 contraseñas incorrectas');
  await expect(error).not.toContainText(message);
});
