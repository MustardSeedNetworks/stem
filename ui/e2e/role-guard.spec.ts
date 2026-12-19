import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { useRole } from './helpers/role';

/**
 * RoleGuard — what the mismatch branch actually does.
 *
 * #638 reported that `RoleGuard` appeared to suppress its children on a role
 * mismatch, contradicting both its source (`{children}` renders in both
 * branches) and its docblock ("the children are still rendered … but a banner
 * is shown"). The observation was real: on /tests/benchmark as `reflector` the
 * banner appears and `rfc2544-config-form` does not.
 *
 * The attribution was wrong. RoleGuard does render its children; the child
 * removed itself, because an effect in `useTestExecution` replaced the whole
 * selection with `['reflect']` in reflector mode and `RFC2544ConfigForm`
 * returns null unless something `rfc2544*` is selected. That effect is gone
 * (stem#2177): every run now names its own tests, so the selection no longer
 * needs to change with the role and survives a role switch. The children
 * therefore render visibly under the banner, which is what these assert.
 */

test.describe('RoleGuard mismatch branch', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('renders the banner AND the guarded subtree on a mismatch', async ({ page }) => {
    await useRole(page, 'reflector');
    await page.goto('/tests/benchmark');

    await expect(page.getByTestId('role-guard-banner')).toBeVisible();

    // The guarded subtree is present: the banner's switch action is a sibling
    // of the children, so its presence alone proves nothing. The page's picker
    // and the form for its default selection are the children.
    await expect(page.getByTestId('test-picker-rfc2544')).toBeVisible();
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible();
  });

  test('offers the switch action, and taking it clears the banner', async ({ page }) => {
    await useRole(page, 'reflector');
    await page.goto('/tests/benchmark');

    await expect(page.getByTestId('role-guard-banner')).toBeVisible();

    await page.getByTestId('role-guard-banner').getByRole('button').click();
    await page.getByTestId('confirm-dialog').getByRole('button', { name: 'Switch role' }).click();

    await expect(page.getByTestId('role-guard-banner')).toHaveCount(0);
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible();
  });

  test('shows no banner and the full form when the role already matches', async ({ page }) => {
    await useRole(page, 'test_master');
    await page.goto('/tests/benchmark');

    await expect(page.getByTestId('role-guard-banner')).toHaveCount(0);
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible();
  });
});

// Every test module sits behind the same RoleGuard. The banner's two states
// are asserted per module so a module dropping out of the guard fails here.
const GUARDED_MODULES = ['benchmark', 'servicetest', 'trafficgen', 'measure', 'certify'] as const;

test.describe('RoleGuard on every test module', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  for (const module of GUARDED_MODULES) {
    test(`${module}: no banner as test_master`, async ({ page }) => {
      await useRole(page, 'test_master');
      await page.goto(`/tests/${module}`);

      await expect(page.getByTestId('page-header-title')).toBeVisible();
      await expect(page.getByTestId('role-guard-banner')).toHaveCount(0);
    });

    test(`${module}: banner warns a reflector`, async ({ page }) => {
      await useRole(page, 'reflector');
      await page.goto(`/tests/${module}`);

      await expect(page.getByTestId('role-guard-banner')).toBeVisible();
    });
  }
});
