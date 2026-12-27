import type { Page } from '@playwright/test';

/**
 * Daemon reads a spec answers itself, so it does not depend on state the
 * shared suite daemon cannot give it.
 */

/**
 * The interface list is stubbed rather than read from the daemon.
 *
 * `/api/v1/interfaces` is behind the API rate limiter, and every worker shares
 * one client IP, so under parallelism a share of those calls come back 429 and
 * the picker renders with nothing but its placeholder. Measured on a local
 * four-worker run: **41 of 99** interface requests were rate-limited. A spec
 * that reads the live list is racing the limiter, and with `retries: 1` and a
 * flake budget of 0 in CI, losing that race once fails the build.
 *
 * Interface *discovery* is covered by rfc2544-journey.spec.ts.
 */
export const STUB_INTERFACE = {
  name: 'e2e0',
  mac: '02:00:00:00:00:01',
  speed: 10000,
  duplex: 'full',
  state: 'up',
  driver: 'e2e',
  physical: true,
  xdp: false,
  score: 90,
  mtu: 1500,
  ipv4: '192.0.2.10',
  ipv6: '',
  usable: true,
  approved: true,
  linkSpeed: { mbps: 10000, source: 'reported' },
};

/**
 * Chooses the first interface that has a link, and returns its name. Where its driver
 * reports no speed, as on macOS and in a daemon without a dataplane, this enters one:
 * no test runs without it, and none runs on an interface that is down.
 */
export async function chooseInterface(page: Page): Promise<string> {
  const select = page.getByTestId('interface-select');
  const known = page.getByTestId('link-speed');
  const asked = page.getByTestId('link-speed-input');
  const refused = page.getByTestId('link-speed-form').getByRole('alert');
  await known.or(asked).waitFor();
  const names = await select
    .locator('option:not([disabled])')
    .evaluateAll((options) => options.map((option) => (option as HTMLOptionElement).value));
  for (const name of names) {
    await select.selectOption(name);
    await known.or(asked).waitFor();
    if (await asked.isVisible()) {
      await asked.fill('1000');
      await asked.press('Enter');
      await known.or(refused).waitFor();
    }
    if (await known.isVisible()) {
      return name;
    }
  }
  throw new Error(`none of the daemon's interfaces has a link: ${names.join(', ')}`);
}

/** Answer the interface list with STUB_INTERFACE. Call before page.goto. */
export async function stubInterfaces(page: Page): Promise<void> {
  await page.route('**/api/v1/interfaces', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([STUB_INTERFACE]),
    });
  });
}

/**
 * Report a run in flight, leaving every other field of `/api/v1/stats` the
 * daemon's own.
 *
 * A real run is exclusive daemon state: one daemon serves the whole suite
 * across both browser projects, and the CI daemon is CGO-less with no
 * dataplane (see reflector-run.spec.ts). The controls that only render while a
 * run is in flight are reachable from a browser only by freezing the polled
 * status, so that is what this does; nothing the run controls send is faked.
 */
export async function freezeStatusRunning(page: Page, currentTest?: string): Promise<void> {
  await stubStatus(page, () => 'running', currentTest);
}

/** Report the status that `status` gives at each poll, and leave the rest as it is. */
export async function stubStatus(
  page: Page,
  status: () => string,
  currentTest?: string,
): Promise<void> {
  await page.route('**/api/v1/stats', async (route) => {
    // Read through the context's own client, not route.fetch(): the app cancels
    // a stats poll it no longer needs, and a route.fetch() response is disposed
    // with the request it answers, which would throw here mid-read.
    const response = await page.request.get(route.request().url());
    const body = (await response.json()) as Record<string, unknown>;
    await route.fulfill({
      response,
      json: {
        ...body,
        testStatus: status(),
        ...(currentTest ? { currentTest } : {}),
      },
    });
  });
}
