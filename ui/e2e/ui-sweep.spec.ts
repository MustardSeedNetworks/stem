import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Locator, type Page } from '@playwright/test';
import { test } from './fixtures';
import { stubCampaigns } from './helpers/campaigns';
import { freezeStatusRunning, stubInterfaces } from './helpers/daemon';
import { stubDevices } from './helpers/devices';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { rail } from './helpers/rail';
import { type StemRole, useRole } from './helpers/role';
import { storedRun, stubRunHistory } from './helpers/run-history';

/**
 * Every page, every control (plan row D-STEM-98, after niac-go#3428).
 *
 * Each rail page is opened in the role whose rail lists it and swept in three
 * states: idle, running, and on the Free licence. On each page every visible
 * control is pressed once per kind, and the guard fails the test on the error
 * boundary, an uncaught exception, a console error, or any 4xx/5xx.
 *
 * What the states mean on stem. One daemon serves the whole suite, CI's is
 * CGO-less with no dataplane, and a run is exclusive daemon state, so "running"
 * freezes the polled status at `running` (helpers/daemon.ts), as
 * stop-outcome.spec.ts does; the Stop controls that state renders are real.
 * "idle" and "running" stub the licence read Professional so the test forms
 * are live rather than the Free preview; "free" is the daemon's own unlicensed
 * answer, where ModuleGate makes each form inert.
 *
 * The page list is checked against both rails, so a page added without sweep
 * coverage fails. The crawl proves "nothing breaks"; the named tests below it
 * prove the controls no other spec drives do what their label says.
 */

/** Every rail page, by the role whose rail lists it, as `nav-item-*` test ids. */
const RAIL_PAGES: Record<StemRole, readonly string[]> = {
  test_master: [
    'nav-item-tests/benchmark',
    'nav-item-tests/servicetest',
    'nav-item-tests/trafficgen',
    'nav-item-tests/measure',
    'nav-item-tests/certify',
    'nav-item-devices',
    'nav-item-campaigns',
    'nav-item-results',
  ],
  reflector: ['nav-item-reflector', 'nav-item-results'],
};

const pathOf = (navId: string) => navId.replace('nav-item-', '/');

/**
 * Controls the crawl does not press, matched on test id and name: they start
 * or stop a run on the shared daemon, switch its role, or delete, clear or
 * export history. Each is driven by its own spec: Run by module-page-run,
 * mef-full-test and rfc2544-subtest-selection; Stop by stop-outcome and
 * reflector-run; the role switch by role-chip-backend; export by
 * history-export; removing a device by devices, a campaign's by campaigns; delete and clear by the named
 * test below.
 */
const NOT_CRAWLED =
  /\b(start|stop|run test|switch|delete|remove|clear|export|sign out)\b|start-test|stop-test/i;

/** One run of each verdict, so Results has rows, a filter and a detail card. */
const STORED_RUNS = [
  storedRun({
    id: 'stem-0a-2',
    testType: 'Y.1564',
    module: 'servicetest',
    status: 'error',
    completedAt: '2026-08-17T11:00:00Z',
    verdict: 'fail',
    error: 'peer unreachable',
  }),
  storedRun({
    id: 'stem-0a-1',
    testType: 'RFC 2544',
    verdict: 'pass',
    result: { status: 'completed', data: { throughput_mbps: 940 } },
  }),
];

type SweepState = 'idle' | 'running' | 'free';

interface Guard {
  problems: string[];
}

function guard(page: Page): Guard {
  const problems: string[] = [];
  const where = () => new URL(page.url()).pathname;
  page.on('pageerror', (error) => {
    problems.push(`uncaught on ${where()}: ${error.message}`);
  });
  page.on('console', (message) => {
    // A failed response is reported once, by the response handler below.
    if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) {
      problems.push(`console on ${where()}: ${message.text()}`);
    }
  });
  page.on('response', (response) => {
    if (response.status() < 400) return;
    const { pathname } = new URL(response.url());
    problems.push(`response: ${response.status()} ${response.request().method()} ${pathname}`);
  });
  return { problems };
}

async function expectNoBoundary(page: Page, where: string) {
  await expect(
    page.getByTestId('error-boundary-fallback'),
    `error boundary on ${where}`,
  ).toHaveCount(0);
}

/** Open the app as `role` in `state`; returns the runs Results shows. Call before page.goto. */
async function prepare(page: Page, role: StemRole, state: SweepState) {
  await skipSetupWizard(page);
  await useRole(page, role);
  await stubInterfaces(page);
  if (state !== 'free') await stubLicence(page, PRO_FEATURES);
  if (state === 'running') {
    await freezeStatusRunning(page, role === 'reflector' ? 'reflect' : 'rfc2544_throughput');
  }
  await stubDevices(page);
  await stubCampaigns(page);
  return stubRunHistory(page, [...STORED_RUNS]);
}

const CONTROLS = [
  'button',
  '[role="tab"]',
  '[role="switch"]',
  'a[href]',
  'summary',
  'select',
  'input[type="checkbox"]',
  'input[type="radio"]',
  'input[type="text"]',
  'input[type="number"]',
  'input:not([type])',
  'tr[tabindex="0"]',
]
  .map((selector) => `${selector}:visible`)
  .join(', ');

interface Control {
  kind: string;
  tag: string;
  type: string;
  inert: boolean;
  opensDialog: boolean;
  disabled: boolean;
  download: boolean;
  external: boolean;
}

/**
 * What a control is. The kind is stable per kind of control: rows repeat one
 * control per run, so a name or number does not make a new kind. Runs in the
 * page, over every control at once.
 */
function describeControls(els: Element[]): Control[] {
  const describe = (el: Element): Control => {
    const generic = (text: string) => text.replace(/\d+/g, 'N').replace(/\s+/g, ' ').trim();
    const tag = el.tagName.toLowerCase();
    const type = el.getAttribute('type') ?? '';
    const testId = el.getAttribute('data-testid') ?? '';
    // A form control is named by its <label>; a radio also by its value.
    const labelled =
      el instanceof HTMLInputElement || el instanceof HTMLSelectElement
        ? `${el.labels?.[0]?.textContent ?? el.name}${el.type === 'radio' ? `=${el.value}` : ''}`
        : el.textContent;
    const name = tag === 'tr' ? '' : (el.getAttribute('aria-label') ?? labelled ?? '');
    const href = el.getAttribute('href') ?? '';
    return {
      kind: `${tag}${type ? `:${type}` : ''}|${generic(testId)}|${generic(name)}`,
      tag,
      type,
      inert: el.closest('[inert]') !== null,
      opensDialog: el.getAttribute('aria-haspopup') === 'dialog',
      disabled:
        (el as HTMLButtonElement).disabled === true || el.getAttribute('aria-disabled') === 'true',
      download: el.hasAttribute('download'),
      external: /^(https?:|mailto:)/.test(href),
    };
  };
  return els.map(describe);
}

/** Press a control the way an operator would. */
async function press(control: Locator, { tag, type }: Control) {
  if (tag === 'select') {
    const values = await control
      .locator('option:not([disabled])')
      .evaluateAll((options) => options.map((option) => (option as HTMLOptionElement).value));
    const last = values.at(-1);
    if (last !== undefined) await control.selectOption(last, { timeout: 10_000 });
    return;
  }
  if (tag === 'input' && type !== 'checkbox' && type !== 'radio') {
    // Empty the field, then put its value back: both pass through validation.
    const value = await control.inputValue({ timeout: 10_000 });
    await control.fill('', { timeout: 10_000 });
    await control.fill(value, { timeout: 10_000 });
    await control.blur();
    return;
  }
  if (type === 'checkbox' || type === 'radio') {
    // The input may be visually hidden behind its label; the label takes the click.
    await control.click({ timeout: 10_000, force: true });
    // A checkbox is left ticked, so the form a ticked test reveals is there to
    // press; one that started ticked is pressed off and back on.
    if (type === 'checkbox' && !(await control.isChecked())) {
      await control.click({ timeout: 10_000, force: true });
    }
    return;
  }
  await control.click({ timeout: 10_000 });
}

/** Most controls a page may offer; a crawl that reaches it is looping. */
const CRAWL_CAP = 200;

/**
 * Press each kind of control on the page once and check the page survives it.
 * Pressing a control can mount or remove others (a ticked test reveals its
 * form), so the page is read again after every press until no kind is left.
 */
async function crawlPage(page: Page, path: string): Promise<string[]> {
  const content = page.getByTestId('page-content');
  const pressed = new Set<string>();
  const passed = new Set<string>();
  for (let step = 0; step < CRAWL_CAP; step++) {
    // Every page carries Refresh: once it is there, the page has rendered and
    // a read of its controls is not of a page still arriving.
    await expect(page.getByTestId('page-refresh')).toBeVisible();
    const controls = await content.locator(CONTROLS).evaluateAll(describeControls);
    const skip = (c: Control) =>
      NOT_CRAWLED.test(c.kind) || c.inert || c.disabled || c.download || c.external;
    for (const c of controls) {
      if (!pressed.has(c.kind) && skip(c)) passed.add(c.kind);
    }
    const index = controls.findIndex((c) => !pressed.has(c.kind) && !passed.has(c.kind));
    const read = controls[index];
    if (read === undefined) return [...pressed];
    pressed.add(read.kind);
    await press(content.locator(CONTROLS).nth(index), read);
    // A control that says it opens a dialog must open one. The help drawer loads
    // lazily, so waiting for it also keeps the Escape below from landing first.
    if (read.opensDialog) await expect(page.getByRole('dialog')).toBeVisible();
    await expectNoBoundary(page, `${path} after "${read.kind}"`);
    // A link is followed to a page that has finished arriving, then left with
    // Back, which is in-app history. Reloading the page instead (page.goto)
    // tears down whatever is in flight, a lazy route chunk or the 1 s stats
    // poll, and WebKit reports each aborted request as an error. The router has
    // pushed the link's address by the time the click returns; `/` then
    // redirects to the role's landing page.
    if (read.tag === 'a') {
      await page.waitForURL((url) => url.pathname !== '/');
      await expect(page.getByTestId('page-refresh')).toBeVisible();
      if (new URL(page.url()).pathname !== path) await page.goBack();
      await page.waitForURL((url) => url.pathname === path);
    }
    expect(new URL(page.url()).pathname, `"${read.kind}" left ${path}`).toBe(path);
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog'), `a dialog left open by "${read.kind}"`).toHaveCount(0);
  }
  throw new Error(`${path}: still finding new controls after ${CRAWL_CAP} presses`);
}

/**
 * Prove the page is in the state the test claims before crawling it, and
 * return the kinds the crawl must reach there.
 */
async function expectState(page: Page, path: string, state: SweepState): Promise<RegExp[]> {
  if (path.startsWith('/tests/')) {
    const running = state === 'running';
    await expect(
      page.getByTestId(running ? 'stop-test-button' : 'start-test-button'),
    ).toBeVisible();
    if (state === 'free') {
      await expect(page.getByTestId('module-gate')).toBeVisible();
      return [/^select\|interface-select\|/];
    }
    await expect(page.getByTestId('module-gate')).toHaveCount(0);
    return [/^input:checkbox\|test-checkbox-/, /^input:number\|\|/];
  }
  if (path === '/reflector') {
    const running = state === 'running';
    await expect(
      page.getByTestId(running ? 'reflector-stop-button' : 'reflector-start-button'),
    ).toBeVisible();
    return [/^input:radio\|\|/];
  }
  if (path === '/devices') {
    await expect(page.getByTestId('device-row-oslo')).toBeVisible();
    // Free may only remove, which the crawl leaves alone; Add is disabled there.
    if (state === 'free') return [];
    const pressable = [/^button:button\|device-add\|/, /^button:button\|device-edit-oslo\|/];
    return state === 'idle' ? [...pressable, /^button:button\|device-probe-oslo\|/] : pressable;
  }
  if (path === '/campaigns') {
    await expect(page.getByTestId('campaigns-table')).toBeVisible();
    return [/^input:checkbox\|campaign-device-oslo\|/, /^input:radio\|campaign-later\|/, /^tr\|/];
  }
  await expect(page.getByTestId('history-table')).toBeVisible();
  return [/^tr\|/, /^input:radio\|\|/];
}

async function railPages(page: Page): Promise<string[]> {
  const sidebar = page.getByTestId('sidebar-desktop');
  await expect(sidebar.getByTestId(/^nav-item-/).first()).toBeVisible();
  return sidebar
    .getByTestId(/^nav-item-/)
    .evaluateAll((items) => items.map((item) => item.getAttribute('data-testid') ?? ''));
}

for (const role of ['test_master', 'reflector'] as const) {
  test(`the ${role} rail lists exactly the pages this sweep covers`, async ({ page }) => {
    await prepare(page, role, 'idle');
    await page.goto('/');
    expect(await railPages(page)).toEqual(RAIL_PAGES[role]);
  });
}

for (const state of ['idle', 'running', 'free'] as const) {
  test.describe(`${state}:`, () => {
    for (const role of ['test_master', 'reflector'] as const) {
      for (const navId of RAIL_PAGES[role]) {
        const path = pathOf(navId);
        test(`every control on ${path} as ${role} works`, async ({ page }, testInfo) => {
          // Certify offers about fifty kinds of control, and each press is read
          // back before the next; 60 s covers it on an idle runner but not on
          // WebKit on a loaded one.
          test.setTimeout(120_000);
          await prepare(page, role, state);
          const watch = guard(page);
          await page.goto(path);
          await expect(page.getByTestId('page-header-title')).toBeVisible();
          await expectNoBoundary(page, `${path} load`);
          const mustPress = await expectState(page, path, state);
          const pressed = await crawlPage(page, path);
          testInfo.annotations.push({
            type: 'pressed',
            description: pressed.join('\n'),
          });
          for (const kind of mustPress) {
            expect(pressed, `pressed a control matching ${kind}`).toContainEqual(
              expect.stringMatching(kind),
            );
          }
          expect(watch.problems).toEqual([]);
        });
      }
    }
  });
}

test('the rail collapses and expands, and every Settings tab opens without an alert', async ({
  page,
}) => {
  await prepare(page, 'test_master', 'idle');
  const watch = guard(page);
  await page.goto('/tests/benchmark');
  const sidebar = page.getByTestId('sidebar-desktop');

  const wide = (await sidebar.boundingBox())?.width ?? 0;
  await rail(page, 'rail-collapse').click();
  await expect.poll(async () => (await sidebar.boundingBox())?.width ?? 0).toBeLessThan(wide);
  await rail(page, 'rail-collapse').click();
  await expect.poll(async () => (await sidebar.boundingBox())?.width ?? 0).toBe(wide);

  await rail(page, 'rail-settings').click();
  const settings = page.getByTestId('settings-drawer');
  await expect(settings).toBeVisible();
  for (const tab of await settings.getByRole('tab').all()) {
    await tab.click();
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(settings.getByRole('alert')).toHaveCount(0);
  }
  await page.getByTestId('settings-drawer-close').click();
  await expect(settings).toBeHidden();
  expect(watch.problems).toEqual([]);
});

test('Refresh on a test page reads the interfaces again', async ({ page }) => {
  await prepare(page, 'test_master', 'idle');
  const watch = guard(page);
  await page.goto('/tests/benchmark');
  await expect(page.getByTestId('interface-select')).toBeVisible();

  const reread = page.waitForRequest(
    (request) => request.url().endsWith('/api/v1/interfaces') && request.method() === 'GET',
  );
  await page.getByTestId('page-refresh').click();
  await reread;
  expect(watch.problems).toEqual([]);
});

test('a disabled Run says what it is waiting for', async ({ page }) => {
  await prepare(page, 'test_master', 'idle');
  const watch = guard(page);
  await page.goto('/tests/benchmark');
  const run = page.getByTestId('start-test-button');
  const reason = page.getByTestId('run-blocked-reason');

  await page.getByTestId('interface-select').selectOption('e2e0');
  await expect(run).toBeDisabled();
  await expect(reason).toHaveText("Enter the reflector's host or IP to run.");

  await page.getByTestId('peer-input').fill('192.0.2.20');
  await page.getByTestId('peer-port-input').fill('0');
  await expect(reason).toHaveText('Enter a reflector port from 1 to 65535 to run.');

  await page.getByTestId('peer-port-input').fill('3842');
  await expect(reason).toHaveCount(0);
  await expect(run).toBeEnabled();
  expect(watch.problems).toEqual([]);
});

test('Results refreshes, deletes the selected run and clears, each after its confirmation', async ({
  page,
}) => {
  const runs = await prepare(page, 'test_master', 'idle');
  const watch = guard(page);
  await page.goto('/results');
  const table = page.getByTestId('history-table');
  await expect(table.getByRole('row', { name: /RFC 2544/ })).toBeVisible();

  // Refresh reads the history again: a run started somewhere else appears.
  runs.unshift(
    storedRun({
      id: 'stem-0a-3',
      testType: 'Y.1731',
      module: 'measure',
      completedAt: '2026-08-17T12:00:00Z',
      verdict: 'pass',
    }),
  );
  await page.getByTestId('page-refresh').click();
  await expect(table.getByRole('row', { name: /Y\.1731/ })).toBeVisible();

  // Delete asks first; Cancel keeps the run.
  await table.getByRole('row', { name: /Y\.1564/ }).click();
  await expect(page.getByTestId('history-detail')).toBeVisible();
  await page.getByTestId('history-delete-run').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await expect(table.getByRole('row', { name: /Y\.1564/ })).toBeVisible();

  await page.getByTestId('history-delete-run').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete run' }).click();
  await expect(table.getByRole('row', { name: /Y\.1564/ })).toHaveCount(0);
  await expect(page.getByTestId('history-detail').getByRole('heading')).not.toHaveText('Y.1564');
  await expect(table.getByRole('row', { name: /RFC 2544/ })).toBeVisible();

  await page.getByTestId('history-clear').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Clear history' }).click();
  await expect(table).toHaveCount(0);
  expect(runs).toEqual([]);
  expect(watch.problems).toEqual([]);
});
