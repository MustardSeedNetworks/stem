import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { useRole } from './helpers/role';

/**
 * The Reflector page's Host readiness card lists what about the host limits
 * latency (ADR-0014 §5). What the daemon finds depends on the CI runner, so
 * the first case only asks that the real endpoint answers and the card
 * renders it; the second stubs one report with every item.
 */

test.describe('host readiness', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'reflector');
  });

  test('renders the daemon’s report', async ({ page }) => {
    const answered = page.waitForResponse('**/api/v1/host/readiness');
    await page.goto('/reflector');
    expect((await answered).status()).toBe(200);
    await expect(page.getByTestId('host-readiness')).toBeVisible();
  });

  test('lists every item the daemon can report', async ({ page }) => {
    const ids = [
      'power_saving',
      'unprivileged_container',
      'realtime_refused',
      'memlock_low',
      'interrupt_coalescing',
    ];
    await page.route('**/api/v1/host/readiness', (route) =>
      route.fulfill({
        json: {
          items: ids.map((id) => ({
            id,
            ...(id === 'interrupt_coalescing' ? { interface: 'eth1', microseconds: 112 } : {}),
            detail: `${id} sentence`,
          })),
        },
      }),
    );
    await page.goto('/reflector');

    for (const id of ids) {
      await expect(page.getByTestId(`host-readiness-${id}`)).toContainText(`${id} sentence`);
    }
    await expect(page.getByTestId('host-readiness-interrupt_coalescing')).toContainText('(eth1)');
    await expect(page.getByTestId('host-readiness-ready')).toHaveCount(0);
  });
});
