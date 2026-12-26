import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Locator, type Page } from '@playwright/test';
import { test } from './fixtures';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';

/**
 * Responsive Design Tests
 *
 * Verify the SPA layout adapts across mobile / tablet / desktop without
 * horizontal overflow, with touch-target sizes that meet accessibility
 * minimums, and that the primary navigation remains usable.
 */

const viewports = {
  mobile: { width: 375, height: 667 },
  tablet: { width: 768, height: 1024 },
  desktop: { width: 1920, height: 1080 },
} as const;

const MIN_TOUCH_TARGET_PX = 32;
// An icon button inside a page may be drawn at the WCAG 2.5.8 minimum: ui-shared
// gives it a 44px hit area on a touch screen.
const MIN_PAGE_ICON_BUTTON_PX = 24;
const MIN_READABLE_FONT_PX = 12;

async function expectNoHorizontalOverflow(page: Page): Promise<void> {
  const body = page.locator('body');
  const scrollWidth = await body.evaluate((el: HTMLElement) => el.scrollWidth);
  const clientWidth = await body.evaluate((el: HTMLElement) => el.clientWidth);
  // 10px tolerance for scrollbar/border rounding.
  expect(scrollWidth, 'page should not require horizontal scroll').toBeLessThanOrEqual(
    clientWidth + 10,
  );
}

async function expectTouchTargetsMeetMinimum(within: Page | Locator): Promise<void> {
  const buttons = within.locator('button:visible');
  const count = await buttons.count();
  expect(count, 'page should render at least one button').toBeGreaterThan(0);

  // Sample up to 10 visible buttons — keeps the assertion fast while
  // catching any genuinely tiny target.
  for (let i = 0; i < Math.min(count, 10); i++) {
    const button = buttons.nth(i);
    if (!(await button.isVisible())) continue;
    const box = await button.boundingBox();
    if (!box) continue;
    const pageIcon = await button.evaluate(
      (node) => node.closest('main') !== null && node.textContent?.trim() === '',
    );
    const least = pageIcon ? MIN_PAGE_ICON_BUTTON_PX : MIN_TOUCH_TARGET_PX;
    expect(box.width).toBeGreaterThanOrEqual(least);
    expect(box.height).toBeGreaterThanOrEqual(least);
  }
}

test.describe('Responsive Design', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('renders on mobile without horizontal overflow', async ({ page }) => {
    await page.setViewportSize(viewports.mobile);
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();

    await expectNoHorizontalOverflow(page);
    await expectTouchTargetsMeetMinimum(page);
  });

  test('renders on tablet with primary heading visible', async ({ page }) => {
    await page.setViewportSize(viewports.tablet);
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
    await expectTouchTargetsMeetMinimum(page);
  });

  test('layout reflows from mobile to desktop without losing the primary heading', async ({
    page,
  }) => {
    await page.setViewportSize(viewports.mobile);
    await page.goto('/');
    const heading = page.getByTestId('page-header-title');
    await expect(heading).toBeVisible();

    await page.setViewportSize(viewports.desktop);
    // The heading should survive the resize. Playwright's expect.toBeVisible
    // auto-waits for layout to settle; no explicit transition delay needed.
    await expect(heading).toBeVisible();
    await expectNoHorizontalOverflow(page);
  });

  test('mobile body text meets minimum readable size', async ({ page }) => {
    await page.setViewportSize(viewports.mobile);
    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
    await expectTouchTargetsMeetMinimum(page);

    // Sample up to 5 visible text elements; flag anything below the
    // readable-font threshold.
    const textElements = page.locator('p, span, div');
    const count = await textElements.count();
    let sampled = 0;
    for (let i = 0; i < count && sampled < 5; i++) {
      const el = textElements.nth(i);
      if (!(await el.isVisible())) continue;
      const fontSize = await el.evaluate((node: Element) =>
        Number.parseFloat(getComputedStyle(node).fontSize),
      );
      expect(fontSize).toBeGreaterThanOrEqual(MIN_READABLE_FONT_PX);
      sampled++;
    }
    expect(
      sampled,
      'page should expose at least one visible text element to size-check',
    ).toBeGreaterThan(0);
  });
});

/**
 * Mobile navigation: below the `lg` breakpoint the rail is `display:none`, and
 * the top bar's menu is the only way to another page.
 *
 * These run with `hasTouch` so the taps are real touch events rather than
 * synthetic mouse clicks — a target that only responds to a mouse would pass
 * a click and fail a tap.
 */
test.describe('Mobile navigation', () => {
  test.use({ viewport: viewports.mobile, hasTouch: true, isMobile: true });

  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    // The module links are the Test Master's rail; a Reflector's has none.
    await useRole(page, 'test_master');
    await page.goto('/');
    // Wait for the shell to finish hydrating before interacting. On webkit the
    // toggle was still being detached and re-attached when a tap landed
    // ("element was detached from the DOM, retrying"), which chromium never
    // showed. Settling on the first paint of real page content is the
    // difference between testing the app and testing its mount.
    await expect(page.getByTestId('page-header-title')).toBeVisible();
  });

  test('the desktop rail is not reachable at a phone width', async ({ page }) => {
    // The premise every other assertion here rests on. If this ever fails,
    // the mobile drawer is redundant and these tests are testing nothing.
    await expect(rail(page, 'rail-settings')).toBeHidden();
  });

  const toggle = (page: Page) => page.getByTestId('mobile-menu-toggle');
  const menu = (page: Page) => page.getByTestId('sidebar-mobile');
  const benchmark = (page: Page) => menu(page).getByTestId('nav-item-tests/benchmark');

  test('the menu names its pages, also when the rail was left collapsed', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await rail(page, 'rail-collapse').click();
    await page.setViewportSize(viewports.mobile);

    await toggle(page).tap();
    await expect(benchmark(page)).toHaveText('Throughput (RFC 2544)');
    await expect(menu(page).getByTestId('rail-sign-out')).toBeInViewport({ ratio: 1 });
    await expectTouchTargetsMeetMinimum(menu(page));
  });

  test('a link in the menu navigates, and browser back closes it too', async ({ page }) => {
    await page.goto('/results');
    await toggle(page).tap();
    await benchmark(page).tap();
    await expect(page).toHaveURL(/\/tests\/benchmark$/);
    await expect(page.getByTestId('page-header-title')).toHaveText('Throughput (RFC 2544)');
    await expect(menu(page)).toBeHidden();

    await toggle(page).tap();
    await expect(benchmark(page)).toHaveAttribute('aria-current', 'page');
    await page.goBack();
    await expect(page).toHaveURL(/\/results$/);
    await expect(menu(page)).toBeHidden();
  });

  test('the menu keeps Tab inside, and Escape closes it', async ({ page }) => {
    await toggle(page).tap();
    await expect(benchmark(page)).toBeVisible();
    for (const key of ['Shift+Tab', 'Tab', 'Tab']) {
      await page.keyboard.press(key);
      expect(await menu(page).evaluate((el) => el.contains(document.activeElement)), key).toBe(
        true,
      );
    }
    await page.keyboard.press('Escape');
    await expect(menu(page)).toBeHidden();
    await expect(toggle(page)).toBeFocused();
  });

  for (const [action, drawer] of [
    ['rail-help', 'help-drawer'],
    ['rail-settings', 'settings-drawer'],
  ] as const) {
    test(`the menu closes when ${action} opens its drawer`, async ({ page }) => {
      await toggle(page).tap();
      await menu(page).getByTestId(action).tap();
      await expect(page.getByTestId(drawer)).toBeVisible();
      await expect(menu(page)).toBeHidden();
    });
  }
});
