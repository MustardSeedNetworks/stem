import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { findHorizontalOverflow } from '@mustardseednetworks/ui-shared/e2e/density';
import { type APIRequestContext, expect } from '@playwright/test';
import type { Campaign } from '../src/types/generated/campaign';
import type { Device } from '../src/types/generated/device-list';
import { test } from './fixtures';
import { BENCH, NO_BENCH, NO_BENCH_REASON } from './helpers/bench';
import { pair } from './helpers/pairing';
import { pdfText } from './helpers/pdf';
import { useRole } from './helpers/role';
import { testCheckbox } from './helpers/settings';

/**
 * A campaign over a real link: the bench's reflector is tested, and the same
 * host on a port nothing reflects on is asked twice and left out. Limits any
 * virtual link meets keep the verdict from being the host's scheduling.
 */
const PLAN = [
  {
    testType: 'y1564_config',
    config: {
      y1564: {
        cir: 1,
        frameSizes: [128],
        configStepDuration: 1,
        perfTestDuration: 1,
        flrThreshold: 1,
        fdThreshold: 1000,
        fdvThreshold: 1000,
      },
    },
  },
];

async function csrf(api: APIRequestContext): Promise<Record<string, string>> {
  const response = await api.get('/api/v1/auth/csrf-token');
  const { token } = (await response.json()) as { token: string };
  return { 'X-CSRF-Token': token };
}

/**
 * A reflector that was tested. A busy runner cannot always drive the link to its
 * limit, and the test is then inconclusive. It must never fail.
 */
const TESTED = {
  state: 'tested',
  verdict: expect.stringMatching(/^(pass|inconclusive)$/),
  attempts: 1,
  identity: 'address_only',
};

const STEM = fileURLToPath(new URL('../../bin/stem', import.meta.url));

test.describe('campaigns', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  // Also after a failure: the bench's daemon is shared, and two devices cannot
  // have one address.
  const saved: string[] = [];
  test.afterEach(async ({ context }) => {
    const headers = await csrf(context.request);
    for (const id of saved.splice(0)) {
      await context.request.delete(`/api/v1/devices/${id}`, { headers });
    }
  });

  /** Saves the bench's reflector, and the same host where nothing reflects. */
  async function saveDevices(api: APIRequestContext): Promise<string[]> {
    const headers = await csrf(api);
    for (const [name, port] of [
      ['Silent', 3999],
      ['Reflector', 3842],
    ] as const) {
      const answer = await api.post('/api/v1/devices', {
        headers,
        data: { name: `Campaign ${name}`, address: BENCH.peer, port },
      });
      expect(answer.status(), await answer.text()).toBe(201);
      saved.push(((await answer.json()) as Device).id);
    }
    return [...saved];
  }

  test('one planned for later starts with Stem open in no browser, and asks a silent device again', async ({
    page,
    context,
  }) => {
    test.setTimeout(120_000);
    const api = context.request;
    const deviceIds = await saveDevices(api);
    const startAt = new Date(Date.now() + 5_000);
    const planned = await api.post('/api/v1/campaigns', {
      headers: await csrf(api),
      data: { deviceIds, interface: BENCH.iface, tests: PLAN, startAt: startAt.toISOString() },
    });
    expect(planned.status(), await planned.text()).toBe(201);
    let campaign = (await planned.json()) as Campaign;
    expect(campaign.status).toBe('scheduled');
    await page.goto('about:blank');

    await expect
      .poll(
        async () => {
          campaign = (await (await api.get(`/api/v1/campaigns/${campaign.id}`)).json()) as Campaign;
          return campaign.status;
        },
        { timeout: 90_000 },
      )
      .toBe('completed');
    const late = new Date(campaign.startedAt ?? 0).getTime() - startAt.getTime();
    expect(late).toBeGreaterThanOrEqual(0);
    expect(late).toBeLessThan(10_000);

    const [silent, reflector] = campaign.devices;
    expect(silent).toMatchObject({ state: 'no_answer', verdict: 'error', attempts: 2 });
    expect(reflector).toMatchObject(TESTED);
    expect(campaign.verdict).toBe('error');
  });

  async function save(
    api: APIRequestContext,
    devices: readonly { name: string; address: string; port: number }[],
  ): Promise<string[]> {
    const headers = await csrf(api);
    const deviceIds: string[] = [];
    for (const data of devices) {
      const answer = await api.post('/api/v1/devices', { headers, data });
      expect(answer.status(), await answer.text()).toBe(201);
      const { id } = (await answer.json()) as Device;
      saved.push(id);
      deviceIds.push(id);
    }
    return deviceIds;
  }

  /** Tests the devices in one campaign and returns how it ended. */
  async function campaignOf(api: APIRequestContext, deviceIds: string[]): Promise<Campaign> {
    const headers = await csrf(api);
    const started = await api.post('/api/v1/campaigns', {
      headers,
      data: { deviceIds, interface: BENCH.iface, tests: PLAN },
    });
    expect(started.status(), await started.text()).toBe(201);
    let campaign = (await started.json()) as Campaign;
    await expect
      .poll(
        async () => {
          campaign = (await (await api.get(`/api/v1/campaigns/${campaign.id}`)).json()) as Campaign;
          return campaign.status;
        },
        { timeout: 90_000 },
      )
      .toBe('completed');
    return campaign;
  }

  test('passes only when every device passes', async ({ context }) => {
    test.setTimeout(120_000);
    const api = context.request;
    const campaign = await campaignOf(
      api,
      await save(api, [
        { name: 'Campaign first', address: BENCH.peer, port: 3842 },
        { name: 'Campaign second', address: BENCH.peer2, port: 3842 },
      ]),
    );
    expect(campaign.devices).toMatchObject([TESTED, TESTED]);
    const everyDevicePassed = campaign.devices.every(({ verdict }) => verdict === 'pass');
    expect(campaign.verdict).toBe(everyDevicePassed ? 'pass' : 'inconclusive');
  });

  test('asks a silent device again at the end, and does not pass with one', async ({ context }) => {
    test.setTimeout(120_000);
    const api = context.request;
    const campaign = await campaignOf(
      api,
      await save(api, [
        { name: 'Campaign silent', address: BENCH.peer, port: 3999 },
        { name: 'Campaign reflector', address: BENCH.peer, port: 3842 },
      ]),
    );
    expect(campaign.devices).toMatchObject([
      { state: 'no_answer', verdict: 'error', attempts: 2 },
      TESTED,
    ]);
    expect(campaign.verdict).toBe('error');
  });

  test('runs a test that needs pairing with a device that is paired, and only then', async ({
    page,
  }) => {
    test.setTimeout(180_000);
    const api = page.request;
    const [id] = await save(api, [{ name: 'Campaign paired', address: BENCH.peer, port: 3842 }]);
    const request = {
      headers: await csrf(api),
      data: {
        deviceIds: [id],
        interface: BENCH.iface,
        tests: [
          {
            testType: 'rfc2889_broadcast',
            config: { rfc2889: { frameSize: 512, duration: 1, warmup: 0, acceptableLoss: 5 } },
          },
        ],
      },
    };
    const refused = await api.post('/api/v1/campaigns', request);
    expect(refused.status()).toBe(400);
    expect(await refused.text()).toContain('not paired: Campaign paired.');

    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    await page.goto('/devices');
    await pair(page, page.getByTestId(`device-row-${id}`), BENCH.pairingCode);
    const started = await api.post('/api/v1/campaigns', request);
    expect(started.status(), await started.text()).toBe(201);
    const { id: campaignId } = (await started.json()) as Campaign;
    await page.goto('/campaigns');
    const detail = page.getByTestId('campaign-detail');
    await expect(detail.getByTestId('campaign-report')).toBeVisible({ timeout: 150_000 });
    await expect(detail.getByTestId(`campaign-outcome-${id}`)).toContainText('Certificate');

    const ended = (await (await api.get(`/api/v1/campaigns/${campaignId}`)).json()) as Campaign;
    expect(ended.devices).toMatchObject([
      {
        ...TESTED,
        identity: 'certificate',
        fingerprint: expect.stringMatching(/^([0-9A-F]{2}:){31}/),
      },
    ]);
  });

  for (const width of [390, 1280]) {
    test(`one is planned, watched, reported and deleted on its page at ${width} px`, async ({
      page,
    }, testInfo) => {
      test.setTimeout(150_000);
      const [silent, reflector] = await saveDevices(page.request);
      await skipSetupWizard(page);
      await useRole(page, 'test_master');
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/campaigns');

      // The plan is what the Tests pages say: shorten it there and come back.
      await page.getByTestId('campaign-change-tests').click();
      for (const id of ['rfc2544_latency', 'rfc2544_frame_loss', 'rfc2544_back_to_back']) {
        await testCheckbox(page, id).uncheck();
      }
      const form = page.getByTestId('rfc2544-config-form');
      for (const size of ['64 B (min)', '128 B', '256 B', '1024 B', '1280 B', '1518 B (max)']) {
        await form.getByRole('checkbox', { name: size, exact: true }).uncheck();
      }
      await form.getByLabel('Duration per Test (s)').fill('1');
      await form.getByLabel('Warmup Duration (s)').fill('0');
      await page.goBack();
      await expect(page.getByTestId('campaign-tests').getByRole('listitem')).toHaveText([
        'RFC 2544: Throughput',
      ]);

      await page.getByTestId('interface-select').selectOption(BENCH.iface);
      await page.getByTestId(`campaign-device-${silent}`).check();
      await page.getByTestId(`campaign-device-${reflector}`).check();
      await page.getByTestId('campaign-start').click();
      const detail = page.getByTestId('campaign-detail');
      await expect(detail.getByTestId('campaign-cancel')).toBeVisible();
      await expect(detail.getByTestId('campaign-report')).toBeVisible({ timeout: 120_000 });
      await expect(detail.getByTestId(`campaign-outcome-${silent}`)).toContainText('No answer');
      await expect(detail.getByTestId(`campaign-outcome-${reflector}`)).not.toContainText(
        'No answer',
      );
      await expect(detail).toContainText('Not passed');
      expect(await findHorizontalOverflow(page)).toEqual([]);

      await detail.getByTestId('campaign-report').click();
      const download = page.waitForEvent('download');
      await page.getByTestId('run-report-create').click();
      const report = testInfo.outputPath('campaign.pdf');
      await (await download).saveAs(report);
      await promisify(execFile)(STEM, ['report', 'verify', report]);
      const words = pdfText(await readFile(report));
      for (const said of [
        'Network test report for several devices',
        'NOT PASSED',
        'NO ANSWER',
        'Campaign Silent',
        'Campaign Reflector',
      ]) {
        expect(words).toContain(said);
      }

      await detail.getByTestId('campaign-delete').click();
      await page
        .getByRole('dialog', { name: 'Delete this campaign?' })
        .getByRole('button', { name: 'Delete campaign' })
        .click();
      await expect(detail.getByTestId(`campaign-outcome-${silent}`)).toHaveCount(0);
    });
  }
});
