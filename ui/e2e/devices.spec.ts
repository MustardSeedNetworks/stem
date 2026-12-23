import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { findHorizontalOverflow } from '@mustardseednetworks/ui-shared/e2e/density';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { BENCH, NO_BENCH, NO_BENCH_REASON } from './helpers/bench';
import { useRole } from './helpers/role';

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
});
