import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';
import { openSettingsTab } from './helpers/settings';

/**
 * Interface approval (D-STEM-95). The suite daemon approves every host
 * interface (scripts/e2e-approve-interfaces.sh), so this spec reports the
 * first one as unapproved until the browser has sent its approval. Everything
 * the approval sends is real: the step-up, the approval route and the
 * daemon's answer ("present", since the file already holds it).
 */
test.describe('interface approval', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  test('choosing an unapproved interface asks for the password once and selects it', async ({
    page,
  }) => {
    let approved = false;
    let target = '';
    await page.route('**/api/v1/interfaces', async (route) => {
      const response = await route.fetch();
      const list = (await response.json()) as { name: string; approved: boolean }[];
      target = list[0]?.name ?? '';
      await route.fulfill({
        response,
        json: list.map((iface, i) => (i === 0 ? { ...iface, approved } : iface)),
      });
    });
    await page.route('**/api/v1/interfaces/approvals', async (route) => {
      const response = await route.fetch();
      if (response.ok()) approved = true;
      await route.fulfill({ response });
    });

    await page.goto('/tests/benchmark');
    const select = page.getByTestId('interface-select');
    await expect(select).toBeVisible({ timeout: 10000 });
    await expect.poll(() => target, { message: 'daemon reported no interfaces' }).not.toBe('');
    const option = select.locator(`option[value="${target}"]`);
    await expect(option).toContainText('needs administrator approval');

    await select.selectOption(target);
    const dialog = page.getByTestId('approve-interface-dialog');
    await expect(dialog).toBeVisible();

    await page.getByTestId('approve-interface-password').fill('not-the-password');
    await page.getByTestId('approve-interface-confirm').click();
    await expect(page.getByTestId('approve-interface-error')).toBeVisible();
    expect(approved).toBe(false);

    await page.getByTestId('approve-interface-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('approve-interface-confirm').click();
    await expect(dialog).toBeHidden();
    expect(approved).toBe(true);
    await expect(select).toHaveValue(target);
    await expect(option).not.toContainText('needs administrator approval');
  });
});

interface Iface {
  name: string;
  approved: boolean;
  usable?: boolean;
}

/** The names the reflector's picker offers: usable ones, or all when none is. */
function pickable(list: Iface[]): string[] {
  const usable = list.filter((iface) => iface.usable === true);
  return (usable.length > 0 ? usable : list).map((iface) => iface.name);
}

/**
 * The reflector flow the owner hit on site 2 (0.47.0): nothing approved yet.
 * The page must not preselect an unapproved interface, and approving happens
 * in the browser: from the picker, from a refused start, or from Settings.
 */
test.describe('interface approval for the reflector', () => {
  let approved: Set<string>;
  let names: string[];

  test.beforeEach(async ({ page }) => {
    approved = new Set();
    names = [];
    await skipSetupWizard(page);
    await useRole(page, 'reflector');
    // CI's daemon is CGO-less and reports no reflector dataplane; the
    // approval flow does not depend on one.
    await page.route('**/api/v1/capabilities', (route) =>
      route.fulfill({
        json: { reflector: { supported: true }, testMaster: { supported: true } },
      }),
    );
    await page.route('**/api/v1/interfaces', async (route) => {
      const response = await route.fetch();
      const list = (await response.json()) as Iface[];
      names = pickable(list);
      await route.fulfill({
        response,
        json: list.map((iface) => ({ ...iface, approved: approved.has(iface.name) })),
      });
    });
    await page.route('**/api/v1/interfaces/approvals', async (route) => {
      const response = await route.fetch();
      if (response.ok()) {
        const { name } = route.request().postDataJSON() as { name: string };
        approved.add(name);
      }
      await route.fulfill({ response });
    });
  });

  test('preselects nothing and approves the interface chosen in the picker', async ({ page }) => {
    await page.goto('/reflector');
    const select = page.getByTestId('header-interface-select');
    await expect(select).toBeVisible({ timeout: 10000 });
    await expect
      .poll(() => names.length, { message: 'daemon reported no interfaces' })
      .toBeGreaterThan(0);
    await expect(select).toHaveValue('');
    await expect(page.getByTestId('reflector-start-button')).toBeDisabled();

    const target = names[0] ?? '';
    await select.selectOption(target);
    const dialog = page.getByTestId('approve-interface-dialog');
    await expect(dialog).toBeVisible();
    await page.getByTestId('approve-interface-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('approve-interface-confirm').click();
    await expect(dialog).toBeHidden();

    await expect(select).toHaveValue(target);
    expect(approved.has(target)).toBe(true);
  });

  test('a start refused for an unapproved interface offers approval in place', async ({ page }) => {
    // The list still says approved (a withdrawn approval the page has not
    // re-read), so the daemon's refusal is what the operator meets.
    await page.route('**/api/v1/interfaces', async (route) => {
      const response = await route.fetch();
      const list = (await response.json()) as Iface[];
      names = pickable(list);
      await route.fulfill({
        response,
        json: list.map((iface) => ({ ...iface, approved: iface.name === names[0] })),
      });
    });
    let starts = 0;
    await page.route('**/api/v1/test/start', (route) => {
      starts += 1;
      const target = names[0] ?? '';
      return route.fulfill({
        status: 403,
        json: {
          code: 'interface_not_approved',
          message: `Interface ${target} needs administrator approval before Stem sends test traffic on it.`,
          hint: `An administrator approves it once in the web UI. Without the web UI, run \`sudo stem interface approve ${target}\` on this host.`,
        },
      });
    });

    await page.goto('/reflector');
    await expect
      .poll(() => names.length, { message: 'daemon reported no interfaces' })
      .toBeGreaterThan(0);
    const target = names[0] ?? '';
    await expect(page.getByTestId('header-interface-select')).toHaveValue(target);
    await page.getByTestId('reflector-start-button').click();

    const refusal = page.getByTestId('start-error-needs-approval');
    await expect(refusal).toBeVisible();
    await expect(refusal.getByTestId('action-error-hint')).not.toContainText('sudo');

    // Approving starts nothing: the operator presses Start again.
    const startsBeforeApproval = starts;
    await refusal.getByTestId('start-error-approve').click();
    await page.getByTestId('approve-interface-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('approve-interface-confirm').click();
    await expect(page.getByTestId('approve-interface-dialog')).toBeHidden();

    await expect(refusal).toBeHidden();
    expect(approved.has(target)).toBe(true);
    expect(starts).toBe(startsBeforeApproval);
  });

  test('Settings lists the interfaces and approves one', async ({ page }) => {
    await page.goto('/reflector');
    await expect
      .poll(() => names.length, { message: 'daemon reported no interfaces' })
      .toBeGreaterThan(0);
    const target = names[0] ?? '';

    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Daemon');
    const row = page.getByTestId(`settings-interface-${target}`);
    await expect(row).toContainText('Needs approval');

    await page.getByTestId(`settings-interface-approve-${target}`).click();
    await page.getByTestId('approve-interface-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('approve-interface-confirm').click();
    await expect(page.getByTestId('approve-interface-dialog')).toBeHidden();

    await expect(row).toContainText('Approved');
    await expect(page.getByTestId(`settings-interface-approve-${target}`)).toBeHidden();
  });
});
