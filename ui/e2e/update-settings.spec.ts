import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * Settings > Updates — against the real daemon, nothing stubbed (STM-21
 * acceptance: the mode round-trips). The suite's daemon was set up with
 * updates off; choosing Check and notify survives a reload, which only the
 * file the daemon wrote can explain; the test chooses Off again so the shared
 * daemon is left as it was found. Nothing presses Check now, so the run makes
 * no update request.
 *
 * One daemon, and so one settings file, serves both browser projects in
 * parallel: two copies of this test would change each other's mode. It runs
 * in Chromium only; the choice's rendering is covered by UpdateSection.test.
 */

test.describe('Update mode', () => {
  test.skip(
    ({ browserName }) => browserName !== 'chromium',
    'the opt-in is one file on the shared daemon',
  );

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('round-trips through the daemon', async ({ page }) => {
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    const off = section.getByTestId('settings-update-mode-off');
    const check = section.getByTestId('settings-update-mode-check');

    await expect(off).toBeChecked();
    await expect(section.getByTestId('settings-update-source')).toHaveText('github');

    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith('/api/v1/update/settings') && response.request().method() === 'PUT',
    );
    // The choice is the daemon's: it moves when the PUT is answered, so the
    // radio is clicked rather than checked.
    await check.click();
    expect((await saved).status()).toBe(200);
    await expect(check).toBeChecked();
    await expect(section.getByTestId('settings-update-availability')).toContainText(
      'Not checked yet.',
    );

    await page.reload();
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(check).toBeChecked();

    await off.click();
    await expect(off).toBeChecked();
    await page.reload();
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(off).toBeChecked();
  });
});

/**
 * A failed save says why and what to do, beside the choice, and the choice
 * does not claim a state the daemon did not keep.
 *
 * The daemon cannot be made to fail this write from a browser (its data
 * directory is private to the run), so the POST is answered with the body the
 * daemon writes for an unwritable settings file: storageError's permission
 * refusal through apierr.Write (internal/api/errors.go).
 */
const offState = {
  settings: { mode: 'off', source: 'github' },
  availability: null,
  lastAttempt: null,
  rollback: null,
  undone: null,
  pendingAction: null,
  runActive: false,
  waitingFor: null,
  updater: null,
};

test.describe('Update mode, failed save', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('shows the reason, the next step and the request ID', async ({ page }) => {
    const refusal = {
      code: 'permission_denied',
      message: 'The service cannot access /var/lib/stem/update.json: permission denied.',
      hint: 'Give the service account write access to it; check with `ls -l /var/lib/stem/update.json`.',
      requestId: 'E2EUPDATESAVE01',
    };
    // The other spec in this file changes the real mode on the shared daemon,
    // so the GET is pinned too: this test starts from "off" whatever that one
    // is doing.
    await page.route('**/api/v1/update', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(offState),
      });
    });
    await page.route('**/api/v1/update/settings', async (route) => {
      await route.fulfill({
        status: 403,
        contentType: 'application/json; charset=utf-8',
        headers: { 'X-Request-ID': refusal.requestId },
        body: JSON.stringify(refusal),
      });
    });

    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    await expect(section.getByTestId('settings-update-mode-off')).toBeChecked();

    await section.getByTestId('settings-update-mode-check').click();

    const error = page.getByTestId('settings-update-error');
    await expect(error.getByTestId('action-error')).toContainText(refusal.message);
    await expect(error.getByTestId('action-error-hint')).toContainText('write access');
    await expect(error.getByTestId('action-error-request-id')).toContainText(refusal.requestId);
    await expect(section.getByTestId('settings-update-mode-off')).toBeChecked();
  });
});

/**
 * Install: a newer release found by a check shows its version, its release
 * notes as text and an Install button; Install asks for the password and
 * sends the step-up token.
 * The daemon cannot be made to find a release from a browser, so the update
 * routes are answered with what it writes; the step-up is the real daemon's.
 */
test.describe('Install a newer release', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('confirms with the password and shows the waiting install', async ({ page }) => {
    const available = {
      ...offState,
      settings: { mode: 'check', source: 'github' },
      availability: {
        checkedAt: '2026-12-16T12:00:00Z',
        running: '0.45.1',
        latest: '0.46.0',
        available: true,
        notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
      },
    };
    let stepUpToken: string | null = null;
    await page.route('**/api/v1/update', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(available),
      });
    });
    await page.route('**/api/v1/update/changelog', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          target: '0.46.0',
          notes: [
            {
              tag: 'v0.46.0',
              body: '<img src=x onerror=alert(1)> Faster RFC 2544 runs',
              publishedAt: '2026-12-15T00:00:00Z',
            },
          ],
        }),
      });
    });
    await page.route('**/api/v1/update/install', async (route) => {
      stepUpToken = route.request().headers()['x-stem-step-up'] ?? null;
      await route.fulfill({
        status: 202,
        contentType: 'application/json',
        body: JSON.stringify({ ...available, pendingAction: 'install' }),
      });
    });

    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');
    await expect(section).toContainText('Version 0.46.0 is available.');
    // The notes are the source's unsigned text: markup is shown, never run.
    const notes = section.getByTestId('settings-update-changelog-release');
    await expect(notes).toContainText('<img src=x onerror=alert(1)> Faster RFC 2544 runs');
    await expect(notes.locator('img')).toHaveCount(0);

    await section.getByTestId('settings-update-install').click();
    await page.getByTestId('settings-update-install-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('settings-update-install-confirm').click();

    await expect(section.getByTestId('settings-update-pending')).toContainText(
      'The install is starting',
    );
    expect(stepUpToken).not.toBeNull();
  });
});

/** Nothing on the host would start the update: the card says so, and what helps. */
test('an install the updater would not take is refused, and works after', async ({ page }) => {
  await skipSetupWizard(page);
  const available = {
    ...offState,
    settings: { mode: 'check', source: 'github' },
    availability: {
      checkedAt: '2026-12-16T12:00:00Z',
      running: '0.45.1',
      latest: '0.46.0',
      available: true,
    },
  };
  let on = false;
  let state: Record<string, unknown> = available;
  await page.route('**/api/v1/update', (route) => route.fulfill({ json: state }));
  await page.route('**/api/v1/update/changelog', (route) =>
    route.fulfill({ json: { target: '0.46.0', notes: [] } }),
  );
  await page.route('**/api/v1/update/install', (route) => {
    if (on) {
      return route.fulfill({ status: 202, json: { ...available, pendingAction: 'install' } });
    }
    const fix = 'sudo systemctl enable --now stem-update.path';
    state = {
      ...available,
      updater: { state: 'off', name: 'stem-update.path', fix, shell: 'posix' },
    };
    return route.fulfill({
      status: 409,
      json: { error: { code: 'conflict', message: 'The updater is switched off.' } },
    });
  });
  await page.goto('/');
  await rail(page, 'rail-settings').click();
  await openSettingsTab(page, 'License & updates');
  const section = page.getByTestId('settings-update-section');
  const install = async () => {
    await section.getByTestId('settings-update-install').click();
    await page.getByTestId('settings-update-install-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('settings-update-install-confirm').click();
  };

  await install();
  const why = section.getByTestId('settings-update-updater-down');
  await expect(why).toContainText('switched off (stem-update.path)');
  await expect(section.getByTestId('settings-update-updater-fix')).toHaveText(
    'sudo systemctl enable --now stem-update.path',
  );
  await expect(page.getByTestId('settings-update-install-dialog')).toHaveCount(0);

  on = true;
  await install();
  await expect(section.getByTestId('settings-update-pending')).toBeVisible();
  await expect(why).toHaveCount(0);
});

/**
 * Roll back: after an update, Roll back names the release it returns to,
 * warns that everything saved since the update is discarded, and sends the
 * step-up token. The rollback point exists only after a real update, so the
 * update routes are answered with what the daemon writes.
 */
test.describe('Roll back an update', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('warns, confirms with the password and shows the waiting rollback', async ({ page }) => {
    const updated = {
      ...offState,
      rollback: { version: '0.45.1', replacedBy: '0.46.0', at: '2026-12-16T03:10:00Z' },
    };
    let stepUpToken: string | null = null;
    await page.route('**/api/v1/update', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(updated),
      });
    });
    let asked: unknown;
    await page.route('**/api/v1/update/rollback', async (route) => {
      stepUpToken = route.request().headers()['x-stem-step-up'] ?? null;
      asked = route.request().postDataJSON();
      await route.fulfill({
        status: 202,
        contentType: 'application/json',
        body: JSON.stringify({ ...updated, pendingAction: 'rollback' }),
      });
    });

    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const section = page.getByTestId('settings-update-section');

    await section.getByTestId('settings-update-rollback').click();
    await expect(page.getByTestId('settings-update-rollback-dialog')).toContainText(
      'Everything saved since then is discarded',
    );
    await page.getByTestId('settings-update-rollback-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('settings-update-rollback-confirm').click();

    await expect(section.getByTestId('settings-update-pending')).toContainText(
      'The rollback is starting',
    );
    expect(asked).toEqual({ version: '0.45.1' });
    expect(stepUpToken).not.toBeNull();
  });
});

test.describe('An update that was undone', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  const undoneState = {
    ...offState,
    settings: { mode: 'automatic', source: 'github' },
    availability: {
      checkedAt: '2026-12-16T12:00:00Z',
      running: '0.45.1',
      latest: '0.46.0',
      available: true,
    },
  };
  const undone = { version: '0.46.0', at: '2026-12-16T03:10:00Z' };

  for (const { cause, over, says, next } of [
    {
      cause: 'start_limit',
      over: { held: true },
      says: 'Install it by hand',
      next: 'until a newer release is out',
    },
    {
      cause: 'start_silent',
      over: { held: true },
      says: 'stopped getting on',
      next: 'until a newer release is out',
    },
    { cause: 'cut_short', over: { held: false }, says: 'was cut off', next: 'tries 0.46.0 again' },
    {
      cause: 'failed',
      over: { held: true, until: '2026-12-23T03:10:00Z' },
      says: 'did not start as it should',
      next: '2026',
    },
  ]) {
    test(`says why and what comes next: ${cause}`, async ({ page }) => {
      await page.route('**/api/v1/update', (route) =>
        route.fulfill({ json: { ...undoneState, undone: { ...undone, cause, ...over } } }),
      );
      await page.route('**/api/v1/update/undone/log', (route) =>
        route.fulfill({ json: { lines: ['opening the database', '<b>out of memory</b>'] } }),
      );
      await page.goto('/');
      await rail(page, 'rail-settings').click();
      await openSettingsTab(page, 'License & updates');

      await expect(page.getByTestId('undone-update-cause')).toContainText(says);
      await expect(page.getByTestId('undone-update-next')).toContainText(next);
      await expect(page.getByTestId('undone-update-log')).toContainText('<b>out of memory</b>');
      await expect(page.getByTestId('undone-update-log').locator('b')).toHaveCount(0);
    });
  }

  test('Install ends the hold', async ({ page }) => {
    const held = { ...undoneState, undone: { ...undone, cause: 'start_limit', held: true } };
    let installed = false;
    await page.route('**/api/v1/update', (route) =>
      route.fulfill({ json: installed ? { ...held, undone: null } : held }),
    );
    await page.route('**/api/v1/update/undone/log', (route) =>
      route.fulfill({ json: { lines: [] } }),
    );
    await page.route('**/api/v1/update/install', (route) => {
      installed = true;
      return route.fulfill({ status: 202, json: { ...held, pendingAction: 'install' } });
    });
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(page.getByTestId('undone-update')).toBeVisible();

    await page.getByTestId('settings-update-install').click();
    await page.getByTestId('settings-update-install-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('settings-update-install-confirm').click();
    await expect(page.getByTestId('settings-update-pending')).toBeVisible();

    await page.reload();
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    await expect(page.getByTestId('settings-update-mode-automatic')).toBeChecked();
    await expect(page.getByTestId('undone-update')).toHaveCount(0);
  });
});
