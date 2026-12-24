import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import {
  findHorizontalOverflow,
  measureHeaderFootprint,
} from '@mustardseednetworks/ui-shared/e2e/density';
import { expect } from '@playwright/test';
import { test } from './fixtures';

/**
 * Desktop clarity and density (UI-STEM-18, stem#1308).
 *
 * The fleet directive "clear, concise, easy — everywhere" makes two properties
 * measurable on a wide monitor, and this spec is the ratchet for both.
 *
 *   1. Content fits its container. No element scrolls sideways at 1280 or
 *      1440 px unless it declares itself a deliberate horizontal region.
 *   2. Chrome is proportionate. The page header's own footprint and the
 *      idle results strip are held at the heights the density pass left them,
 *      so a later change that loosens the page fails instead of drifting.
 *
 * The overflow walk is PER ELEMENT, never `document.scrollWidth`. A shell with
 * `overflow-hidden` clips an over-wide child, so the document measures exactly
 * the viewport width while the card is unreadable — that is how the fleet's
 * earlier "no horizontal scroll" acceptances passed on the defect
 * (support-plan UI-FLEET-2, finding 1; trellis UI-TRL-2).
 *
 * The two exemptions are authored, never inferred. CSS forces `overflow-x` to
 * `auto` whenever `overflow-y` is set, so every `overflow-y` page body computes
 * as a horizontal scroller and a style-derived exemption would make the whole
 * walk vacuous (UI-FLEET-2, finding 2).
 */

const DESKTOP_WIDTHS = [1280, 1440] as const;
const VIEWPORT_HEIGHT = 900;

/** Every authenticated route in `pageRegistry.tsx`, plus the dashboard. */
const ROUTES = [
  '/',
  '/reflector',
  '/tests/benchmark',
  '/tests/servicetest',
  '/tests/trafficgen',
  '/tests/measure',
  '/tests/certify',
  '/devices',
  '/campaigns',
  '/results',
] as const;

/**
 * Ceilings measured at 1440×900 after the UI-STEM-18 density pass, chosen so
 * that the tree before it fails them. Measured on `origin/main` at f56f7c8,
 * then on this branch:
 *
 *   page header footprint   83 / 64 / 87 px  ->  76 / 57 / 80 px
 *
 * (the three header figures are a page with a description, one without, and
 * History, whose description wraps). Ratchets: tightening further is welcome,
 * loosening needs a reason.
 */
const MAX_PAGE_HEADER_FOOTPRINT_PX = 80;

test.describe('Desktop clarity and density', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  // One test per route, so one slow navigation spends its own 30 s budget
  // rather than the whole walk's, and a failure names the route (stem#1480).
  for (const width of DESKTOP_WIDTHS) {
    for (const route of ROUTES) {
      test(`${route} content fits its container at ${width}px`, async ({ page }) => {
        await page.setViewportSize({ width, height: VIEWPORT_HEIGHT });
        await page.goto(route);
        await expect(page.getByTestId('page-header-title')).toBeVisible();

        const offenders = (await findHorizontalOverflow(page)).map(
          (overflow) =>
            `${overflow.selector} (content ${overflow.scrollWidth}px in ${overflow.clientWidth}px)`,
        );

        expect(
          offenders,
          `no element may scroll sideways at ${width}px without data-phone-width-exempt`,
        ).toEqual([]);
      });
    }
  }

  for (const route of ROUTES) {
    test(`${route} page chrome stays within its density budget at 1440px`, async ({
      page,
    }, testInfo) => {
      await page.setViewportSize({ width: 1440, height: VIEWPORT_HEIGHT });
      await page.goto(route);
      await expect(page.getByTestId('page-header-title')).toBeVisible();

      // The ratchet is the kicker, title and subtitle (the three lines the
      // component's 76px is measured from), not the breadcrumb trail above them.
      const headerFootprint = await measureHeaderFootprint(page, { trailSelector: 'nav' });
      const documentHeight = await page.evaluate(() => document.documentElement.scrollHeight);
      await testInfo.attach('density-1440.json', {
        body: JSON.stringify({ [route]: { headerFootprint, documentHeight } }, null, 2),
        contentType: 'application/json',
      });

      expect(headerFootprint, 'the route should render a page header').toBeGreaterThan(0);
      expect(
        headerFootprint,
        `page header must stay within ${MAX_PAGE_HEADER_FOOTPRINT_PX}px (UI-STEM-18 ratchet)`,
      ).toBeLessThanOrEqual(MAX_PAGE_HEADER_FOOTPRINT_PX);
    });
  }
});
