import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { useRole } from './helpers/role';

/**
 * #1315 — a mutation retried after a token refresh must carry a FRESH CSRF token.
 *
 * The daemon keys CSRF tokens by sha256(bearer) (internal/auth/csrf.go), so a
 * successful `/auth/refresh` mints an access token whose session key holds no
 * token. `authFetch` retried with the cached one, the daemon answered 403, and
 * `authFetch` returns a non-401 retry verbatim — so the 403 went straight to
 * the caller and the button failed with nothing useful on screen. The 403
 * branch further down never runs on this path, which is why the defect had no
 * self-healing retry to hide behind.
 *
 * NOTHING on the path under test is stubbed. A `route.fulfill` mock accepts a
 * request whatever header it carries, which is exactly how the defect survived
 * `auth-store.test.ts`'s "401 → refresh succeeds" case — green throughout.
 *
 * The vehicle is `POST /api/v1/test/start` from the Benchmark page: the one
 * mutating route that is both behind `auth: true` (so an absent access token
 * really is a 401) and issued through `authFetch`. Its verdict is the daemon's
 * own — a CGO-less build has no dataplane and will refuse the run — and that
 * is fine: this spec is about the request reaching the handler with a valid
 * token, not about the run succeeding. `/api/v1/license/*` cannot serve here
 * (no `auth: true`, so it never 401s) and the role switch goes through
 * `fetchWithCsrf`, which has no refresh path at all.
 */

const ACCESS_COOKIE = 'stem_access';
const START_ROUTE = '/api/v1/test/start';

test.describe('mutation after token refresh', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    // Test Master is the role that may run tests; as a reflector the module
    // page only warns and never offers a start control.
    await useRole(page, 'test_master');
  });

  test('retries with a new CSRF token and reaches the handler', async ({ page, context }) => {
    await page.goto('/tests/benchmark');
    await expect(page.getByTestId('rfc2544-config-form')).toBeVisible({ timeout: 10000 });
    const iface = page.getByTestId('interface-select');
    const value = await iface.locator('option').nth(1).getAttribute('value');
    expect(value, 'daemon reported no interfaces to select').toBeTruthy();
    await iface.selectOption(value as string);
    await page.getByTestId('peer-input').fill('192.0.2.10');

    const start = page.getByTestId('start-test-button');
    await expect(start).toBeEnabled();

    // First start primes the CSRF cache with a token minted for the CURRENT
    // bearer — the precondition the defect needs.
    const primedStart = page.waitForResponse((r) => r.url().endsWith(START_ROUTE));
    await start.click();
    const primedToken = (await primedStart).request().headers()['x-csrf-token'] ?? '';
    expect(primedToken, 'the first start carried no CSRF token').not.toBe('');

    // Which request takes the 401 — this mutation or the one-second stats
    // poll — is a race, and the assertions below deliberately do not depend on
    // winning it. Pinning the exact 401 -> refresh -> retry ordering is the
    // unit test's job (auth-store.test.ts), which controls every response.
    // Listen before expiring: a poll-driven refresh can complete before the
    // next line runs, and a listener registered after it waits out the test
    // timeout (#1455).
    const refreshed = page.waitForResponse(
      (r) => r.url().endsWith('/api/v1/auth/refresh') && r.status() === 200,
    );
    // Expire the access token only, in one call. The refresh cookie must never
    // be absent: a poll landing in that gap fails its refresh and ends the
    // session.
    await context.clearCookies({ name: ACCESS_COOKIE });

    const settledStart = page.waitForResponse(
      (r) => r.url().endsWith(START_ROUTE) && r.status() !== 401 && r.status() !== 403,
    );
    await expect(start).toBeEnabled();
    await start.click();
    // A refresh really happened — otherwise the cookie never expired and the
    // rest of this test would pass without exercising anything.
    await refreshed;
    // If the stats poll refreshes after this mutation has already read the
    // cached token, its first attempt can legitimately get 403. authFetch then
    // invalidates that stale token and retries, so neither 401 nor 403 is a
    // settled response. Waiting for that terminal response directly avoids
    // racing Playwright's response event listener in WebKit.
    const response = await settledStart;
    const settledToken = response.request().headers()['x-csrf-token'] ?? '';
    expect(settledToken).not.toBe('');
    expect(settledToken).not.toBe(primedToken);
  });
});
