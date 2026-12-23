import { type APIRequestContext, expect } from '@playwright/test';
import type { Campaign } from '../src/types/generated/campaign';
import type { Device } from '../src/types/generated/device-list';
import { test } from './fixtures';
import { BENCH, NO_BENCH, NO_BENCH_REASON } from './helpers/bench';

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

test.describe('campaigns', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test('a silent device is asked again at the end and keeps the whole from passing', async ({
    page,
  }) => {
    test.setTimeout(120_000);
    const api = page.request;
    const headers = await csrf(api);
    const devices: Device[] = [];
    for (const [name, port] of [
      ['Silent', 3999],
      ['Reflector', 3842],
    ] as const) {
      const saved = await api.post('/api/v1/devices', {
        headers,
        data: { name: `Campaign ${name}`, address: BENCH.peer, port },
      });
      expect(saved.status(), await saved.text()).toBe(201);
      devices.push((await saved.json()) as Device);
    }
    const started = await api.post('/api/v1/campaigns', {
      headers,
      data: { deviceIds: devices.map((d) => d.id), interface: BENCH.iface, tests: PLAN },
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

    const [silent, reflector] = campaign.devices;
    expect(silent).toMatchObject({ state: 'no_answer', verdict: 'error', attempts: 2 });
    expect(reflector).toMatchObject({
      state: 'tested',
      verdict: 'pass',
      attempts: 1,
      identity: 'address_only',
    });
    expect(campaign.verdict).toBe('error');

    for (const { id } of devices) {
      await api.delete(`/api/v1/devices/${id}`, { headers });
    }
  });
});
