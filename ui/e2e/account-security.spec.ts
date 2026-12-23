import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import type { Browser, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { TEST_CREDENTIALS } from './helpers/auth';
import { type OwnDaemon, test } from './helpers/own-daemon';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';
import { totpCode } from './helpers/totp';

/**
 * The administrator account from the operator's side: two-step sign-in,
 * lockout, a password change, recovery from the host and the end of a
 * session. Nothing is stubbed; each test has a daemon of its own.
 */

const WRONG = 'not-the-password-58';
const NEW_PASSWORD = 'quartz-meadow-falcon-lantern-58';
/** internal/auth/lockout.go MaxFailedLogins. */
const LIMIT = 5;

async function submitPassword(page: Page, password: string): Promise<void> {
  await page.getByTestId('login-username').fill(TEST_CREDENTIALS.username);
  await page.getByTestId('login-password').fill(password);
  await page.getByTestId('login-submit').click();
}

async function signIn(page: Page, password: string): Promise<void> {
  await page.goto('/');
  await submitPassword(page, password);
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
}

async function signOut(page: Page): Promise<void> {
  await rail(page, 'rail-sign-out').click();
  await expect(page.getByTestId('login-title')).toBeVisible();
}

async function openAccount(page: Page): Promise<void> {
  await rail(page, 'rail-settings').click();
  await openSettingsTab(page, 'Account');
  await expect(page.getByTestId('account-section')).toBeVisible();
}

/** Turns on two-step sign-in; returns the key and the code that is now spent. */
async function enrolTotp(page: Page, password: string): Promise<{ secret: string; used: string }> {
  await openAccount(page);
  await page.getByTestId('totp-set-up').click();
  await page.getByTestId('account-current-password').fill(password);
  await page.getByTestId('account-confirm').click();
  const secret = (await page.getByTestId('totp-secret').textContent()) ?? '';
  const used = totpCode(secret);
  await page.getByTestId('totp-code').fill(used);
  await page.getByTestId('account-confirm').click();
  await expect(page.getByTestId('account-success')).toHaveText('Authenticator app turned on.');
  await page.getByTestId('settings-drawer-close').click();
  return { secret, used };
}

/** A second browser signed in to the same daemon. */
async function otherBrowser(browser: Browser, daemon: OwnDaemon): Promise<Page> {
  const context = await browser.newContext({
    baseURL: daemon.url,
    ignoreHTTPSErrors: true,
    storageState: { cookies: [], origins: [] },
  });
  const page = await context.newPage();
  await signIn(page, daemon.password);
  return page;
}

test('two-step sign-in asks for a code and takes each code once', async ({ page, daemon }) => {
  await signIn(page, daemon.password);
  const { secret, used } = await enrolTotp(page, daemon.password);
  await signOut(page);

  // The code that turned it on is spent; reusing it sends the operator back
  // to the password.
  await submitPassword(page, daemon.password);
  await page.getByTestId('login-totp-code').fill(used);
  await page.getByTestId('login-totp-submit').click();
  await expect(page.getByTestId('login-error')).toContainText('That code was wrong');
  await expect(rail(page, 'rail-sign-out')).toBeHidden();

  await submitPassword(page, daemon.password);
  await page.getByTestId('login-totp-code').fill(totpCode(secret, 1));
  await page.getByTestId('login-totp-submit').click();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
});

test('wrong passwords lock sign-in without saying so, and leave a live session alone', async ({
  page,
  browser,
  daemon,
}) => {
  const working = await otherBrowser(browser, daemon);
  await page.goto('/');
  for (let guess = 0; guess < LIMIT; guess++) {
    const refused = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/login'));
    await submitPassword(page, WRONG);
    expect((await refused).status()).toBe(401);
  }
  const wrong = await page.getByTestId('login-error').textContent();

  // Locked, the right password is refused in the same words as a wrong one.
  const locked = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/login'));
  await submitPassword(page, daemon.password);
  expect((await locked).status()).toBe(401);
  await expect(page.getByTestId('login-error')).toHaveText(wrong ?? '');

  await working.reload();
  await expect(rail(working, 'rail-sign-out')).toBeVisible();
  await working.context().close();
});

test('a password change keeps this browser signed in and ends every other session', async ({
  page,
  browser,
  daemon,
}) => {
  await signIn(page, daemon.password);
  const other = await otherBrowser(browser, daemon);

  await openAccount(page);
  await page.getByTestId('account-password-change').click();
  await page.getByTestId('account-current-password').fill(WRONG);
  await page.getByTestId('account-new-password').fill(NEW_PASSWORD);
  await page.getByTestId('account-confirm').click();
  await expect(page.getByTestId('account-section')).toContainText('The current password is wrong.');

  await page.getByTestId('account-current-password').fill(daemon.password);
  await page.getByTestId('account-confirm').click();
  await expect(page.getByTestId('account-success')).toContainText('Password changed.');
  await page.reload();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();

  await other.reload();
  await expect(other.getByTestId('login-title')).toBeVisible();
  await submitPassword(other, daemon.password);
  await expect(other.getByTestId('login-error')).toBeVisible();
  await submitPassword(other, NEW_PASSWORD);
  await expect(rail(other, 'rail-sign-out')).toBeVisible();
  await other.context().close();
});

test('recovery on the host sets a password, lifts a lock and turns two-step sign-in off', async ({
  page,
  browser,
  daemon,
}) => {
  const working = await otherBrowser(browser, daemon);
  await enrolTotp(working, daemon.password);
  await page.goto('/');
  for (let guess = 0; guess < LIMIT; guess++) {
    const response = await page.request.post('/api/v1/auth/login', {
      data: { username: TEST_CREDENTIALS.username, password: WRONG },
    });
    expect(response.status()).toBe(401);
  }

  await page.getByTestId('login-forgot-password').click();
  const trigger = join(daemon.dataDir, 'recovery', 'recover');
  await expect(page.getByTestId('recovery-trigger-step')).toContainText(trigger);
  await writeFile(trigger, '');
  const tokenFile = join(daemon.dataDir, 'recovery', 'recovery-token');
  await expect(page.getByTestId('recovery-token-step')).toContainText(tokenFile);

  await page.getByTestId('recovery-token').fill('not-the-token');
  await page.getByTestId('recovery-password').fill(NEW_PASSWORD);
  await page.getByTestId('recovery-submit').click();
  await expect(page.getByTestId('recovery-page')).toContainText('That token is wrong');

  await page.getByTestId('recovery-token').fill((await readFile(tokenFile, 'utf8')).trim());
  await page.getByTestId('recovery-submit').click();
  await expect(page.getByTestId('recovery-done')).toBeVisible();
  await page.getByTestId('recovery-sign-in').click();

  // Straight in: no lock, and no code asked for.
  await submitPassword(page, NEW_PASSWORD);
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
  await working.reload();
  await expect(working.getByTestId('login-title')).toBeVisible();
  await working.context().close();
});

test('a reload renews an expired access token; a session that is over asks for a sign-in', async ({
  page,
  context,
  playwright,
  daemon,
}) => {
  const accessToken = async () =>
    (await context.cookies()).find((cookie) => cookie.name === 'stem_access')?.value;
  await signIn(page, daemon.password);
  const first = await accessToken();
  expect(first).toBeTruthy();

  // The browser drops the access cookie when it expires; the refresh cookie
  // outlives it.
  await context.clearCookies({ name: 'stem_access' });
  await page.reload();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
  const second = await accessToken();
  expect(second).toBeTruthy();
  expect(second).not.toBe(first);

  // Reloading while the page is renewing it: a refresh token works once, so
  // the new page needs the old one's answer.
  const renewing = page.waitForRequest('**/api/v1/auth/refresh');
  await context.clearCookies({ name: 'stem_access' });
  await renewing;
  await page.reload();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();

  // A restart ends every session. The open page finds out by itself.
  await daemon.restart(playwright.request);
  await expect(page.getByTestId('login-title')).toBeVisible();
  await expect(page.getByTestId('login-notice')).toBeVisible();
});

test('two tabs that renew one session at the same moment both stay signed in', async ({
  page,
  context,
  daemon,
}) => {
  await signIn(page, daemon.password);
  const tabs = [page, await context.newPage()];
  await Promise.all(tabs.map((tab) => tab.goto('/')));
  for (const tab of tabs) await expect(rail(tab, 'rail-sign-out')).toBeVisible();

  // Neither renewal leaves until both tabs have sent one, so both carry the
  // same refresh token and only one of them can be given a session for it.
  const held: (() => void)[] = [];
  await context.route('**/api/v1/auth/refresh', async (route) => {
    await new Promise<void>((go) => {
      held.push(go);
      if (held.length >= tabs.length) for (const release of held) release();
    });
    await route.continue();
  });
  await context.clearCookies({ name: 'stem_access' });
  await Promise.all(tabs.map((tab) => tab.reload()));
  for (const tab of tabs) await expect(rail(tab, 'rail-sign-out')).toBeVisible();
  await context.unroute('**/api/v1/auth/refresh');

  // The session itself survived, not only what the tabs show.
  await page.reload();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
});

/** Fills in the password form with a new password the policy refuses. */
async function fillRefusedPassword(page: Page, current: string): Promise<void> {
  await openAccount(page);
  await page.getByTestId('account-password-change').click();
  await page.getByTestId('account-current-password').fill(current);
  await page.getByTestId('account-new-password').fill('too-short');
}

/** Sends the form and resolves once the daemon has answered about the password itself. */
async function passwordRefused(page: Page): Promise<void> {
  const answered = page.waitForResponse(
    (r) => r.url().endsWith('/api/v1/auth/password') && r.status() === 400,
  );
  await page.getByTestId('account-confirm').click();
  await answered;
}

test('an account action after an idle spell renews the session first', async ({
  page,
  context,
  daemon,
}) => {
  await signIn(page, daemon.password);
  await fillRefusedPassword(page, daemon.password);
  await context.clearCookies({ name: 'stem_access' });
  await passwordRefused(page);
  await expect(page.getByTestId('login-title')).toHaveCount(0);
});

test('a tab goes on after another tab renewed the session', async ({ page, context, daemon }) => {
  await signIn(page, daemon.password);
  await fillRefusedPassword(page, daemon.password);
  await passwordRefused(page);

  // The other tab renews the session for both while this one is quiet, so this
  // one still holds the CSRF token of the session that was replaced.
  await page.route('**/api/**', (route) => route.abort());
  await context.clearCookies({ name: 'stem_access' });
  const other = await context.newPage();
  await other.goto('/');
  await expect(rail(other, 'rail-sign-out')).toBeVisible();
  await page.unroute('**/api/**');

  await passwordRefused(page);
  await expect(page.getByTestId('login-title')).toHaveCount(0);
});

test('a renewal the daemon is too busy for keeps the session', async ({
  page,
  context,
  daemon,
}) => {
  await signIn(page, daemon.password);
  await context.route('**/api/v1/auth/refresh', (route) =>
    route.fulfill({
      status: 429,
      headers: { 'Retry-After': '1' },
      json: { code: 'rate_limited', message: 'Too many attempts from this address.' },
    }),
  );
  await context.clearCookies({ name: 'stem_access' });

  // The open page stays up while its polls are refused, and a reload offers
  // Retry, not sign-in.
  await page.waitForResponse('**/api/v1/auth/refresh');
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
  await page.reload();
  await expect(page.getByTestId('auth-unreachable')).toBeVisible();
  await expect(page.getByTestId('login-title')).toHaveCount(0);

  await context.unroute('**/api/v1/auth/refresh');
  await page.getByTestId('auth-retry').click();
  await expect(rail(page, 'rail-sign-out')).toBeVisible();
});

test.describe('with the sign-in limit a customer has', () => {
  // The suite raises the limit; this is the daemon's own default.
  test.use({ daemonEnv: { STEM_AUTH_RATE_LIMIT: '5' } });

  test('reloading the sign-in page does not use up the sign-in', async ({ page, daemon }) => {
    const renewals: number[] = [];
    page.on('response', (response) => {
      if (response.url().endsWith('/api/v1/auth/refresh')) renewals.push(response.status());
    });
    for (let load = 0; load < 10; load++) {
      await page.goto('/');
      await expect(page.getByTestId('login-title')).toBeVisible();
    }
    // Each load asked whether there was a session to renew, and got an answer.
    expect(renewals).toEqual(Array(10).fill(401));

    await submitPassword(page, daemon.password);
    await expect(rail(page, 'rail-sign-out')).toBeVisible();
  });
});
