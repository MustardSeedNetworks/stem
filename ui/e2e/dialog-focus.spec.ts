import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * The password field is disabled while the password is checked, and a browser
 * takes the focus away from a disabled field. After a refusal the dialog must
 * have it back, or Escape and Tab no longer reach it (roots#792). jsdom keeps
 * the focus on a disabled field, so only a browser can show this. The refusal
 * is stubbed: a real one counts towards the lockout on the shared daemon.
 */
test('Escape and Tab still work in the update dialog after a refused password', async ({
  page,
}) => {
  const state = {
    settings: { mode: 'check', source: 'github' },
    availability: {
      checkedAt: '2026-12-15T10:00:00Z',
      running: '1.0.0',
      latest: '99.0.0',
      available: true,
      notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v99.0.0',
    },
    lastAttempt: null,
    rollback: null,
    pendingAction: null,
    runActive: false,
    waitingFor: null,
    updater: null,
  };
  await skipSetupWizard(page);
  await page.route('**/api/v1/update', (route) => route.fulfill({ json: state }));
  const password = page.getByTestId('settings-update-install-password');
  await page.route('**/api/v1/auth/step-up', async (route) => {
    // The focus is lost once the disabled field is drawn, so answer after that.
    await expect(password).toBeDisabled();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => setTimeout(done))));
    await route.fulfill({
      status: 403,
      json: { code: 'forbidden', message: 'The password is not correct.', field: 'password' },
    });
  });
  await page.goto('/');
  await rail(page, 'rail-settings').click();
  await openSettingsTab(page, 'License & updates');
  const dialog = page.getByTestId('settings-update-install-dialog');
  const refuse = async () => {
    await page.getByTestId('settings-update-install').click();
    await password.fill('not the password');
    await page.keyboard.press('Enter');
    await expect(dialog).toContainText('The password is not correct.');
  };

  await refuse();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();

  await refuse();
  await page.keyboard.press('Tab');
  await expect(dialog.locator(':focus')).toHaveCount(1);
});
