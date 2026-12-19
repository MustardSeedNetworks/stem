import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { AUTH_STORAGE_STATE } from '@mustardseednetworks/ui-shared/e2e/auth';
import { type BrowserContext, test as base } from '@playwright/test';
import { signIn } from './helpers/sign-in';

/**
 * Each worker signs in once and carries its own session from test to test.
 *
 * Refresh tokens rotate: each works once, and presenting a rotated one ends the
 * whole session. When every context started from the one global-setup login,
 * the first test to refresh (an access token lives 15 minutes) rotated the
 * shared refresh token, and the next context to refresh presented the old one
 * and signed the suite out. A worker runs one test at a time, so its session is
 * refreshed by one context at a time, and the session cookies each test leaves
 * behind, rotated tokens included, are what the next test in that worker starts
 * from. Nothing else carries over: local storage and any other cookie stay as
 * the sign-in left them, so a test cannot leak a role or a route into the next.
 *
 * Specs that override storageState (an unauthenticated context) are left alone.
 */
const SIGNED_IN = resolve(AUTH_STORAGE_STATE);

function isSuiteSession(storageState: unknown): boolean {
  return typeof storageState === 'string' && resolve(storageState) === SIGNED_IN;
}

const SESSION_COOKIES = new Set(['stem_access', 'stem_refresh']);

type StoredState = Awaited<ReturnType<BrowserContext['storageState']>>;

/**
 * Write the context's session cookies into the worker's state file, leaving the
 * rest of the file as the sign-in wrote it. Reports false when the test ended
 * the session, so the caller signs in again.
 */
async function carrySession(context: BrowserContext, path: string): Promise<boolean> {
  const live = (await context.cookies()).filter((c) => SESSION_COOKIES.has(c.name));
  if (!live.some((c) => c.name === 'stem_refresh' && c.value !== '')) {
    return false;
  }
  const state = JSON.parse(await readFile(path, 'utf8')) as StoredState;
  state.cookies = [...state.cookies.filter((c) => !SESSION_COOKIES.has(c.name)), ...live];
  await writeFile(path, JSON.stringify(state, null, 2));
  return true;
}

export const test = base.extend<object, { workerSession: string }>({
  workerSession: [
    async ({ browser }, use, workerInfo) => {
      const path = resolve(`playwright/.auth/worker-${workerInfo.parallelIndex}.json`);
      const { baseURL, ignoreHTTPSErrors } = workerInfo.project.use;
      const context = await browser.newContext({ baseURL, ignoreHTTPSErrors });
      try {
        await signIn(context);
        await context.storageState({ path });
      } finally {
        await context.close();
      }
      await use(path);
    },
    { scope: 'worker' },
  ],

  storageState: async ({ storageState, workerSession }, use) => {
    await use(isSuiteSession(storageState) ? workerSession : storageState);
  },

  // A route handler that is still awaiting its own request when the test ends
  // has that response disposed under it by teardown, and the read throws
  // (#2338). Teardown waits for in-flight handlers, so none outlives its test.
  page: async ({ page }, use) => {
    await use(page);
    await page.unrouteAll({ behavior: 'wait' });
  },

  context: async (
    { context, storageState, workerSession, browser, baseURL, ignoreHTTPSErrors },
    use,
  ) => {
    await use(context);
    if (storageState !== workerSession) {
      return;
    }
    // Carry the session forward, or sign in again when the test ended it.
    if (await carrySession(context, workerSession)) {
      return;
    }
    const fresh = await browser.newContext({ baseURL, ignoreHTTPSErrors });
    try {
      await signIn(fresh);
      await fresh.storageState({ path: workerSession });
    } finally {
      await fresh.close();
    }
  },
});
