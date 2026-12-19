import { loginViaApi } from '@mustardseednetworks/ui-shared/e2e/auth';
import type { BrowserContext } from '@playwright/test';

import { TEST_CREDENTIALS } from './auth.ts';

/**
 * Sign the E2E daemon in on `context`; the caller persists the session.
 * Two callers share it so they cannot drift apart: e2e/global-setup.ts (the
 * suite) and e2e/phone-width-sign-in.ts (the fleet's 390px gate, which drives
 * its own Playwright and runs this file under plain `node` — hence the
 * explicit `.ts` import above).
 *
 * The daemon is claimed with `stem setup --password-stdin` before it starts
 * (scripts/e2e-daemon.sh), so there is no setup wizard to complete first;
 * e2e/first-run-setup.spec.ts covers the wizard on a daemon of its own. The
 * login goes through the context's own request client so the Secure session
 * cookies land in the jar the page then uses, and the SPA is mounted signed in
 * before the caller saves the state.
 */
export async function signIn(context: BrowserContext): Promise<void> {
  if (TEST_CREDENTIALS.password === '') {
    throw new Error(
      'sign-in: E2E_ADMIN_PASSWORD is not set; start the daemon with scripts/e2e-daemon.sh',
    );
  }
  await loginViaApi(context.request, TEST_CREDENTIALS);

  const page = await context.newPage();
  try {
    await page.goto('/');
    // The flag keeps the SPA's auth check from flashing the login modal before
    // the cookie-based session probe lands.
    await page.evaluate(() => {
      window.localStorage.setItem('stem-authenticated', 'true');
    });
  } finally {
    await page.close();
  }
}
