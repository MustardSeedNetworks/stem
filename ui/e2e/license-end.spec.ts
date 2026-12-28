import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { setLanguage } from '@mustardseednetworks/ui-shared/e2e/languageLayout';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { test as ownDaemonTest } from './helpers/own-daemon';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

/**
 * A paid license near its end and past it (D-STEM-168), and one that does not work. Only the production
 * key signs a license the suite's daemon accepts, so its answer is stubbed
 * with what internal/api's TestAPaidLicenseTerm pins the daemon to. The last
 * test stubs nothing: it runs scripts/build-license-e2e.sh's build and license.
 */

const DAY = 24 * 60 * 60 * 1000;

async function stubLicense(page: Page, body: Record<string, unknown>): Promise<void> {
  await page.route('**/api/v1/license', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        isTrialMode: false,
        tier: 2,
        tierName: 'Professional',
        trialAvailable: false,
        licenseKey: '…abcd',
        deviceHash: 'abcdef0123456789',
        ...body,
      }),
    }),
  );
}

test.describe('the end of a license', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  for (const [term, days] of [
    ['ending', 30],
    ['last_days', 7],
  ] as const) {
    test(`warns on every page ${days} days before`, async ({ page }) => {
      await stubLicense(page, {
        activated: true,
        term,
        daysRemaining: days,
        expiresAt: new Date(Date.now() + days * DAY).toISOString(),
        features: ['reflector', 'rfc2544'],
      });
      for (const path of ['/reflector', '/tests/benchmark', '/results']) {
        await page.goto(path);
        const notice = page.getByTestId('license-notice');
        await expect(notice).toContainText(`in ${days} days`, { timeout: 10000 });
        await expect(notice).toContainText('To renew, contact Mustard Seed Networks');
      }
    });
  }

  test('an expired license is renewed, not replaced by a trial', async ({ page }) => {
    await stubLicense(page, {
      activated: false,
      term: 'expired',
      daysRemaining: 0,
      expiresAt: new Date(Date.now() - DAY).toISOString(),
      features: ['reflector'],
      saved: true,
      reason: 'expired',
    });
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('license-notice')).toContainText('Your license expired on', {
      timeout: 10000,
    });
    const pitch = page.getByTestId('module-gate-pitch');
    await expect(pitch).toContainText('To renew, contact Mustard Seed Networks');
    await expect(pitch).not.toContainText('trial');

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const drawer = page.getByTestId('settings-drawer');
    await expect(drawer.getByText('Expired', { exact: true })).toBeVisible();
    await expect(drawer.getByTestId('license-term')).toContainText(
      'but a PDF report of them needs a license.',
    );
    await expect(drawer.getByPlaceholder('MSN1.<payload>.<signature>')).toBeVisible();
    await expect(drawer.getByRole('button', { name: /trial/i })).toHaveCount(0);
  });

  test('the License page names the features in Spanish, on a desk and on a phone', async ({
    page,
  }, info) => {
    await setLanguage(page, 'stem-language', 'es');
    await stubLicense(page, {
      activated: true,
      daysRemaining: 200,
      features: ['reflector', 'reports', 'trafficgen', 'campaigns', 'api_tokens', 'rfc2544'],
    });
    await page.goto('/');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Licencia y actualizaciones');
    const drawer = page.getByTestId('settings-drawer');
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 900 });
      for (const name of ['Informes PDF', 'Generador de tráfico', 'Campañas', 'Tokens de API']) {
        await expect(drawer.getByText(name, { exact: true })).toBeInViewport({ ratio: 1 });
      }
      await info.attach(`license-${width}`, {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    }
  });
});

/**
 * What internal/api answers for a license or a trial that is saved and grants
 * nothing (D-STEM-187), with what the page says of it.
 */
const PROBLEMS = [
  [
    'wrong_device',
    /earlier version.*cannot be started again.*stem license --deactivate/,
    /versión anterior.*no se puede volver a iniciar.*stem license --deactivate/,
  ],
  ['withdrawn', /no longer valid.*Settings > License/, /ya no es válida.*Configuración > Licencia/],
  [
    'not_in_force',
    /not in force.*Settings > License/,
    /no está en vigor.*Configuración > Licencia/,
  ],
  ['unreadable', /cannot read.*stem logs/, /no puede leer.*stem logs/],
  ['no_machine_id', /machine ID.*systemd-machine-id-setup/, /máquina.*systemd-machine-id-setup/],
  ['unavailable', /could not start.*stem logs/, /no pudo iniciarse.*stem logs/],
  ['trial_start', /no valid start date.*date and time/, /inicio válida.*la fecha y la hora/],
  [
    'trial_ended',
    /trial has ended.*Settings > License/,
    /prueba ha terminado.*Configuración > Licencia/,
  ],
] as const;

test.describe('a license that does not work', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  for (const [index, language] of ['en', 'es'].entries()) {
    test(`is on every page with its next step, in ${language}`, async ({ page }) => {
      await setLanguage(page, 'stem-language', language);
      const notice = page.getByTestId('license-notice');
      for (const [reason, ...texts] of PROBLEMS) {
        await page.unroute('**/api/v1/license');
        await stubLicense(page, {
          activated: false,
          saved: true,
          reason,
          isTrialMode: reason.startsWith('trial'),
          daysRemaining: 0,
          features: ['reflector'],
        });
        for (const path of ['/reflector', '/results']) {
          await page.goto(path);
          await expect(notice, `${reason} on ${path}`).toHaveText(texts[index] ?? '', {
            timeout: 10000,
          });
          await expect(notice.getByRole('button')).toHaveCount(reason === 'trial_ended' ? 1 : 0);
        }
      }
    });
  }

  test('an ended trial is announced until it is closed', async ({ page }) => {
    await stubLicense(page, {
      activated: false,
      saved: true,
      reason: 'trial_ended',
      isTrialMode: true,
      daysRemaining: 0,
      expiresAt: new Date(Date.now() - DAY).toISOString(),
      features: ['reflector'],
    });
    await page.goto('/reflector');
    const notice = page.getByTestId('license-notice');
    await notice.getByRole('button').click({ timeout: 10000 });
    await expect(notice).toHaveCount(0);

    const answered = page.waitForResponse('**/api/v1/license');
    await page.goto('/results');
    await answered;
    await expect(page.getByTestId('license-notice')).toHaveCount(0);
  });

  test('a host that never had a license says nothing', async ({ page }) => {
    await stubLicense(page, {
      activated: false,
      saved: false,
      reason: 'no_machine_id',
      daysRemaining: 0,
      features: ['reflector'],
    });
    const answered = page.waitForResponse('**/api/v1/license');
    await page.goto('/reflector');
    await answered;
    await expect(page.getByTestId('license-notice')).toHaveCount(0);
  });
});

const BUILD = resolve(import.meta.dirname, '../../bin/license-e2e');

ownDaemonTest.describe('a license in its last days on a real daemon', () => {
  // scripts/run-e2e-dataplane.sh builds it, so there a missing one is a failure.
  ownDaemonTest.skip(
    !(process.env.STEM_E2E_REFLECTOR === '1' || existsSync(`${BUILD}/key`)),
    'scripts/build-license-e2e.sh has not run',
  );
  ownDaemonTest.use({ daemonEnv: { E2E_STEM: `${BUILD}/stem` } });

  ownDaemonTest('works, and warns on every page', async ({ page, daemon, playwright }) => {
    const signIn = async (): Promise<void> => {
      await page.goto('/');
      await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
      await page.getByTestId('login-password').fill(daemon.password);
      await page.getByTestId('login-submit').click();
      await expect(rail(page, 'rail-sign-out')).toBeVisible();
    };
    const notice = page.getByTestId('license-notice');
    await signIn();
    await expect(notice).toHaveCount(0);

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'License & updates');
    const drawer = page.getByTestId('settings-drawer');
    await drawer
      .getByPlaceholder('MSN1.<payload>.<signature>')
      .fill(readFileSync(`${BUILD}/key`, 'utf8'));
    await drawer.getByRole('button', { name: 'Activate License' }).click();
    await expect(drawer.getByText('Licensed', { exact: true })).toBeVisible();
    await expect(drawer.getByTestId('license-term')).toContainText('in 7 days');

    // The daemon reads the license back from its file.
    await daemon.restart(playwright.request);
    await signIn();
    for (const path of ['/reflector', '/tests/benchmark', '/results']) {
      await page.goto(path);
      await expect(notice).toContainText('in 7 days');
      await expect(notice).toContainText('To renew, contact Mustard Seed Networks');
    }
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('peer-input')).toBeVisible();
    await expect(page.getByTestId('module-gate')).toHaveCount(0);
  });
});
