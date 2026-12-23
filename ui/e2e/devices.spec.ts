import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { findHorizontalOverflow } from '@mustardseednetworks/ui-shared/e2e/density';
import { expect, type Locator, type Page } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { BENCH, NO_BENCH, NO_BENCH_REASON } from './helpers/bench';
import { useRole } from './helpers/role';

/** Pairs the test master itself as a reflector, reached at host, and returns the code. */
async function ownPairingCode(page: Page, host: string): Promise<string> {
  await useRole(page, 'reflector');
  await page.goto('/reflector');
  await page.getByTestId('reflector-pairing-make').click();
  await page.getByTestId('make-pairing-code-host').fill(host);
  await page.getByTestId('make-pairing-code-password').fill(TEST_CREDENTIALS.password);
  await page.getByTestId('make-pairing-code-confirm').click();
  const code = await page.getByTestId('reflector-pairing-code').locator('code').textContent();
  expect(code).toMatch(/^stem-pair-1\./);
  return code ?? '';
}

async function turnOwnPairingOff(page: Page): Promise<void> {
  await useRole(page, 'reflector');
  await page.goto('/reflector');
  await page.getByTestId('reflector-pairing-off').click();
  await expect(page.getByTestId('reflector-pairing-off')).toHaveCount(0);
}

async function pair(page: Page, row: Locator, code: string): Promise<void> {
  await row.getByTestId(/^device-pair-/).click();
  await page.getByTestId('pair-device-code').fill(code);
  await page.getByTestId('pair-device-password').fill(TEST_CREDENTIALS.password);
  await page.getByTestId('pair-device-confirm').click();
  await expect(page.getByTestId('pair-device-dialog')).toHaveCount(0);
}

/**
 * The saved devices against a real daemon and a real reflector: the one at the
 * far end of the bench answers a probe, and the same host on a port nothing
 * reflects on does not. It needs a licensed daemon with a dataplane, which only
 * the bench has.
 */
test.describe('devices', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  for (const width of [390, 1280]) {
    test(`a device is added, probed, changed and removed at ${width} px`, async ({ page }) => {
      await skipSetupWizard(page);
      await useRole(page, 'test_master');
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/devices');

      const name = `Bench ${width}`;
      await page.getByTestId('device-add').click();
      await page.getByTestId('device-name').fill(name);
      await page.getByTestId('device-address').fill('reflector.example');
      await page.getByTestId('device-save').click();
      await expect(page.getByTestId('device-address')).toHaveAttribute('aria-invalid', 'true');
      await page.getByTestId('device-address').fill(BENCH.peer);
      await page.getByTestId('device-address').press('Enter');
      await expect(page.getByTestId('device-dialog')).toHaveCount(0);

      // The daemon kept it, not the page.
      await page.reload();
      const row = page.getByTestId(/^device-row-/).filter({ hasText: name });
      await expect(row).toContainText(`${BENCH.peer}:3842`);

      await page.getByTestId('interface-select').selectOption(BENCH.iface);
      const probe = row.getByTestId(/^device-probe-[A-Z0-9]+$/);
      const result = row.getByTestId('device-probe-result');
      await probe.click();
      await expect(result).toContainText('Answered', { timeout: 20_000 });
      await expect(result).toContainText('5 of 5 frames came back');

      await row.getByTestId(/^device-edit-/).click();
      await page.getByTestId('device-port').fill('3999');
      await page.getByTestId('device-save').click();
      await expect(row).toContainText(`${BENCH.peer}:3999`);
      await expect(result).toHaveCount(0);
      await expect(probe).toBeEnabled();
      await probe.click();
      await expect(result).toContainText('No answer', { timeout: 20_000 });
      expect(await findHorizontalOverflow(page)).toEqual([]);

      await row.getByTestId(/^device-remove-/).click();
      await page
        .getByRole('dialog', { name: new RegExp(name) })
        .getByRole('button', { name: 'Remove' })
        .click();
      await expect(row).toHaveCount(0);
    });
  }

  test('a device is paired by a code from a Reflector page, and unpaired', async ({ page }) => {
    await skipSetupWizard(page);
    const code = await ownPairingCode(page, '192.0.2.77');
    await useRole(page, 'test_master');
    await page.goto('/devices');
    await page.getByTestId('device-add').click();
    await page.getByTestId('device-name').fill('Paired bench');
    await page.getByTestId('device-address').fill('192.0.2.77');
    await page.getByTestId('device-save').click();
    const row = page.getByTestId(/^device-row-/).filter({ hasText: 'Paired bench' });
    await expect(row).toContainText('Not paired');

    await row.getByTestId(/^device-pair-/).click();
    await page.getByTestId('pair-device-code').fill(code);
    await page.getByTestId('pair-device-password').fill('not the password');
    await page.getByTestId('pair-device-confirm').click();
    await expect(page.getByTestId('pair-device-error')).toBeVisible();
    await page.getByTestId('pair-device-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('pair-device-password').press('Enter');
    await expect(page.getByTestId('pair-device-dialog')).toHaveCount(0);

    // The daemon kept it, and the certificate fits on a phone.
    await page.setViewportSize({ width: 390, height: 900 });
    await page.reload();
    await expect(row).toContainText(/([0-9A-F]{2}:){31}[0-9A-F]{2}/);
    expect(await findHorizontalOverflow(page)).toEqual([]);

    await row.getByTestId(/^device-forget-/).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Forget pairing' }).click();
    await expect(row).toContainText('Not paired');
    await row.getByTestId(/^device-remove-/).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
    await expect(row).toHaveCount(0);

    await turnOwnPairingOff(page);
  });

  test('a probe says whether the paired reflector answered, and refuses another one', async ({
    page,
  }) => {
    test.setTimeout(90_000);
    await skipSetupWizard(page);
    // A certificate that the reflector at the far end does not have.
    const wrong = await ownPairingCode(page, BENCH.peer);
    await turnOwnPairingOff(page);

    await useRole(page, 'test_master');
    await page.goto('/devices');
    await page.getByTestId('device-add').click();
    await page.getByTestId('device-name').fill('Proven bench');
    await page.getByTestId('device-address').fill(BENCH.peer);
    await page.getByTestId('device-save').click();
    const row = page.getByTestId(/^device-row-/).filter({ hasText: 'Proven bench' });
    await page.getByTestId('interface-select').selectOption(BENCH.iface);
    const probe = row.getByTestId(/^device-probe-[A-Z0-9]+$/);
    const result = row.getByTestId('device-probe-result');

    await pair(page, row, wrong);
    await probe.click();
    await expect(result).toContainText('Probe failed', { timeout: 20_000 });
    await expect(result).toContainText('is not the one you paired with');

    await row.getByTestId(/^device-forget-/).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Forget pairing' }).click();
    await expect(result).toHaveCount(0);
    await pair(page, row, BENCH.pairingCode);
    await expect(probe).toBeEnabled();
    await probe.click();
    await expect(result).toContainText('The paired reflector answered', { timeout: 20_000 });
    await expect(result).toContainText('5 of 5 frames came back');

    await row.getByTestId(/^device-remove-/).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
    await expect(row).toHaveCount(0);
  });
});
