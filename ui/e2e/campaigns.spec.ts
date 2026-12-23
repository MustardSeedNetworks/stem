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

  // Also after a failure: the bench's daemon is shared, and two devices cannot
  // have one address.
  const saved: string[] = [];
  test.afterEach(async ({ context }) => {
    const headers = await csrf(context.request);
    for (const id of saved.splice(0)) {
      await context.request.delete(`/api/v1/devices/${id}`, { headers });
    }
  });

  /** Saves the devices, tests them all in one campaign and returns how it ended. */
  async function campaignOf(
    api: APIRequestContext,
    devices: readonly { name: string; address: string; port: number }[],
  ): Promise<Campaign> {
    const headers = await csrf(api);
    const deviceIds: string[] = [];
    for (const data of devices) {
      const answer = await api.post('/api/v1/devices', { headers, data });
      expect(answer.status(), await answer.text()).toBe(201);
      const { id } = (await answer.json()) as Device;
      saved.push(id);
      deviceIds.push(id);
    }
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

  test.beforeEach(() => {
    test.setTimeout(120_000);
  });

  const PASSED = { state: 'tested', verdict: 'pass', attempts: 1, identity: 'address_only' };

  test('passes when every device passes', async ({ context }) => {
    const campaign = await campaignOf(context.request, [
      { name: 'Campaign first', address: BENCH.peer, port: 3842 },
      { name: 'Campaign second', address: BENCH.peer2, port: 3842 },
    ]);
    expect(campaign.devices).toMatchObject([PASSED, PASSED]);
    expect(campaign.verdict).toBe('pass');
  });

  test('asks a silent device again at the end, and does not pass with one', async ({ context }) => {
    const campaign = await campaignOf(context.request, [
      { name: 'Campaign silent', address: BENCH.peer, port: 3999 },
      { name: 'Campaign reflector', address: BENCH.peer, port: 3842 },
    ]);
    expect(campaign.devices).toMatchObject([
      { state: 'no_answer', verdict: 'error', attempts: 2 },
      PASSED,
    ]);
    expect(campaign.verdict).toBe('error');
  });
});
