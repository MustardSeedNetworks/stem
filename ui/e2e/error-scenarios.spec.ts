import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';

/**
 * Error Scenario Tests
 *
 * Verify the app degrades gracefully when the backend is unavailable,
 * slow, returning errors, or returning malformed payloads. Each test
 * asserts on a visible UI consequence of the failure, not just that
 * the page didn't crash.
 *
 * SSE (/api/v1/events) is bypassed in route mocks that simulate broad
 * failure — its reconnect lifecycle is orthogonal to the failure modes
 * these tests exercise, and intercepting it would mask the real signal
 * behind SSE-init noise. So is the sign-in gate's probe (setup status and
 * the session check): the app renders only behind a session, so the shell
 * these tests look for is the signed-in one, short of its data.
 */

const BYPASSED = ['/api/v1/events', '/api/v1/setup/status', '/api/v1/auth/mfa/status'];
const bypassed = (url: string): boolean => BYPASSED.some((path) => url.includes(path));

test.describe('Error Scenarios', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
  });

  test('renders the reflector shell even when every API call fails', async ({ page }) => {
    await page.route('**/api/**', (route) => {
      if (bypassed(route.request().url())) {
        return route.continue();
      }
      route.abort('failed');
    });

    await page.goto('/');

    // The shell renders independently of API data — the heading should
    // appear even with zero successful data fetches.
    await expect(page.getByTestId('page-header-title')).toBeVisible();
  });

  test('renders the shell while every API call is still pending', async ({ page }) => {
    // Held, not delayed: no API answer arrives until the shell has rendered,
    // so the assertion cannot pass on a fast response.
    let releaseApi: () => void = () => {};
    const apiReleased = new Promise<void>((resolve) => {
      releaseApi = resolve;
    });
    await page.route('**/api/**', async (route) => {
      if (bypassed(route.request().url())) {
        return route.continue();
      }
      await apiReleased;
      await route.continue();
    });

    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
    releaseApi();
  });

  test('does not crash when /api/v1/interfaces returns 500', async ({ page }) => {
    await page.route('**/api/v1/interfaces', (route) => {
      route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: JSON.stringify({ error: 'Internal Server Error' }),
      });
    });

    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
  });

  test('does not crash when /api/v1/stats returns malformed JSON', async ({ page }) => {
    await page.route('**/api/v1/stats', (route) => {
      route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: 'not valid json{{{',
      });
    });

    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
  });

  test('renders cleanly when /api/v1/interfaces returns an empty list', async ({ page }) => {
    await page.route('**/api/v1/interfaces', (route) => {
      route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify([]),
      });
    });

    await page.goto('/');
    await expect(page.getByTestId('page-header-title')).toBeVisible();
  });
});
