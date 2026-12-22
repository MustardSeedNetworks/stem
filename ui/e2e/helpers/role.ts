import type { Page } from '@playwright/test';

/**
 * Role helpers for the module-page specs.
 *
 * The daemon keeps the role and RoleContext reads it once signed in; until
 * then it shows the one localStorage last saw (`stem-role`). The specs share a
 * daemon, so the role is answered here instead of switched there.
 * Doing it via addInitScript rather than clicking the header RoleChip keeps
 * these specs independent of the chip's own behaviour, which
 * role-chip-backend.spec.ts already covers against the real /api/v1/mode call.
 */

export const ROLE_STORAGE_KEY = 'stem-role';

export type StemRole = 'reflector' | 'test_master';

/**
 * Start the app in a role. A switch made later still reaches the daemon. Must be called before
 * page.goto, like skipSetupWizard.
 */
export async function useRole(page: Page, role: StemRole): Promise<void> {
  await page.addInitScript(
    ([key, value]) => {
      window.localStorage.setItem(key, value);
    },
    [ROLE_STORAGE_KEY, role] as const,
  );
  await page.route('**/api/v1/mode', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({ json: { mode: role } });
    } else {
      await route.fallback();
    }
  });
}
