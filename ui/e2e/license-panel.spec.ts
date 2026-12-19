import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * License panel — against the real daemon, with nothing stubbed.
 *
 * #1247: the panel called `/api/license*` (no `/v1`, so the SPA handler
 * answered index.html with HTTP 200), sent no `X-Csrf-Token` on the two POSTs
 * (403 from the CSRF manager) and posted `{key}` where the Go type declares
 * `licenseKey` (400 from the strict decoder). None of it was visible: every
 * failure was mapped to "connection failed".
 *
 * These deliberately do NOT `route.fulfill` the license endpoints. A mock
 * accepts a request whether or not it carries the CSRF header and whatever
 * path it is sent to, which is exactly how three breaks shipped at once
 * (the same lesson as #1080's role switch).
 *
 * Activation with a valid key is not exercised here: keys are Ed25519-signed
 * and the private key lives only in the keygen tool, so no test key exists to
 * sign one. What a real daemon can prove is that a typed key reaches the
 * activation handler and comes back with the daemon's own verdict — which is
 * the defect. The request/body/header contract is pinned in
 * ui/src/components/LicenseSection.request.test.tsx.
 */

test.describe('License panel', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('loads status from the versioned route', async ({ page }) => {
    const status = page.waitForResponse(
      (response) =>
        response.url().endsWith('/api/v1/license') && response.request().method() === 'GET',
    );
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');

    const response = await status;
    expect(response.status()).toBe(200);
    // index.html also comes back 200; the content type is what separates the
    // API from the SPA fallback the unversioned path used to hit.
    expect(response.headers()['content-type']).toContain('application/json');

    // "Loading…" is where the panel sat for the whole of #1247.
    const drawer = page.getByTestId('settings-drawer');
    await expect(drawer.getByText('Not Activated')).toBeVisible();
  });

  test('the key field keeps focus when the drawer focuses late (#1372)', async ({ page }) => {
    // The drawer moves focus to its first element on the next animation frame.
    // WebKit can deliver that frame after the field is already focused, which
    // sent the typed key to the close button. Holding the clock delivers the
    // frame at exactly that moment, every run.
    await page.clock.install();
    await page.goto('/');
    const drawer = page.getByTestId('settings-drawer');
    // The first open loads the drawer's code at full speed; the second, with
    // the clock held, is the one under test.
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(drawer.getByText('Not Activated')).toBeVisible();
    await drawer.getByTestId('settings-drawer-close').click();
    await expect(drawer).toBeHidden();

    await page.clock.pauseAt(new Date(Date.now() + 60_000));
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(drawer.getByText('Not Activated')).toBeVisible();

    const field = drawer.getByPlaceholder('MSN1.<payload>.<signature>');
    await field.focus();
    await page.clock.runFor(100);

    await expect(field).toBeFocused();
    await expect(drawer.getByTestId('settings-drawer-close')).not.toBeFocused();
  });

  test('an activation attempt reaches the daemon with CSRF and is answered', async ({ page }) => {
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const drawer = page.getByTestId('settings-drawer');
    await expect(drawer.getByText('Not Activated')).toBeVisible();

    await drawer.getByPlaceholder('MSN1.<payload>.<signature>').fill('MSN1.eyJ2IjoxfQ.c2ln');

    const activate = page.waitForResponse((response) =>
      response.url().endsWith('/api/v1/license/activate'),
    );
    await drawer.getByRole('button', { name: 'Activate License', exact: true }).click();

    const response = await activate;
    // 403 is the CSRF rejection, 404/HTML the SPA fallback. The handler's own
    // refusal of this unsigned key is a 400 carrying roots' typed
    // licence reason and its next step (ADR-0006).
    expect(response.status()).toBe(400);
    expect(response.request().headers()['x-csrf-token'] ?? '').not.toBe('');

    const body = (await response.json()) as {
      code: string;
      message: string;
      hint: string;
      field: string;
    };
    expect(body.code).toBe('invalid_input');
    expect(body.field).toBe('licenseKey');
    expect(body.hint).not.toBe('');

    // The daemon's verdict and next step, not the blanket network message.
    const error = drawer.getByTestId('action-error');
    await expect(error).toContainText(body.message);
    await expect(error.getByTestId('action-error-hint')).toContainText(body.hint);
    await expect(error.getByTestId('action-error-request-id')).not.toBeEmpty();
  });
});
