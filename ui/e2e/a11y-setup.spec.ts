import { readFile } from 'node:fs/promises';
import { isSetupStatus } from '@mustardseednetworks/auth-ui/firstrun';
import { axeViolations, tabTo } from '@mustardseednetworks/ui-shared/e2e/a11y';
import { disableAnimations } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, test } from '@playwright/test';
import axe from 'axe-core';
import { OwnDaemon } from './helpers/own-daemon';

/**
 * First-run setup with no pointer, and axe on each step (FR-A11Y). Claiming is
 * one-shot and first-run-setup.spec.ts claims the suite's unclaimed daemon, so
 * this starts one of its own.
 */
test.use({ storageState: { cookies: [], origins: [] } });

test('sets Stem up from the keyboard alone', async ({ page, playwright, browserName }) => {
  test.skip(browserName === 'webkit', 'Safari tabs to buttons only by setting');
  await disableAnimations(page);
  await page.addInitScript({ content: axe.source });
  const daemon = await OwnDaemon.startUnclaimed(playwright.request);
  try {
    await page.goto(`${daemon.url}/`);
    const status: unknown = await (
      await page.request.get(`${daemon.url}/api/v1/setup/status`)
    ).json();
    if (!isSetupStatus(status) || !status.setupCodeStep) throw new Error('no setup code step');
    const code = (await readFile(status.setupCodeStep.file, 'utf8')).trim();

    const control = (id: string) => page.getByTestId(id);
    await tabTo(page, control('setup-code'));
    await page.keyboard.type(code);
    await tabTo(page, control('setup-password'));
    await page.keyboard.type(`${crypto.randomUUID()}-Aa1`);
    expect(await axeViolations(page), 'account').toEqual([]);
    await tabTo(page, control('setup-account-continue'));
    await page.keyboard.press('Enter');

    // Arrow keys move the choice within a radio group.
    await tabTo(page, control('setup-updates-on'));
    await page.keyboard.press('ArrowDown');
    await expect(control('setup-updates-off')).toBeChecked();
    expect(await axeViolations(page), 'updates').toEqual([]);
    await tabTo(page, control('setup-submit'));
    await page.keyboard.press('Enter');

    await expect(control('setup-secure-skip')).toBeVisible({ timeout: 30_000 });
    expect(await axeViolations(page), 'secure').toEqual([]);
    await tabTo(page, control('setup-secure-skip'));
    await page.keyboard.press('Enter');

    await expect(control('setup-readiness-continue')).toBeVisible();
    expect(await axeViolations(page), 'readiness').toEqual([]);
    await tabTo(page, control('setup-readiness-continue'));
    await page.keyboard.press('Enter');

    await tabTo(page, control('setup-role-test-master'));
    await page.keyboard.press('Space');
    expect(await axeViolations(page), 'role').toEqual([]);
    await tabTo(page, control('setup-role-finish'));
    await page.keyboard.press('Enter');
    await expect(control('page-header-title')).toBeVisible();
  } finally {
    await daemon.remove();
  }
});
