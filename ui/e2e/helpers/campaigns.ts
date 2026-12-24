import type { Page } from '@playwright/test';
import type { Campaign } from '../../src/types/generated/campaign';

const CAMPAIGN: Campaign = {
  id: 'NIGHT',
  status: 'completed',
  verdict: 'error',
  startAt: '2026-12-22T22:00:00Z',
  startedAt: '2026-12-22T22:00:00Z',
  endedAt: '2026-12-22T22:40:00Z',
  interface: 'e2e0',
  deviceCount: 2,
  startedBy: 'admin',
  stemVersion: '0.56.0',
  stemCommit: 'abcdef0',
  tests: [{ testType: 'rfc2544_throughput' }],
  devices: [
    {
      deviceId: 'oslo',
      name: 'Oslo',
      address: '192.0.2.10',
      port: 3842,
      identity: 'address_only',
      state: 'tested',
      verdict: 'pass',
      attempts: 1,
      runId: 'stem-0a-1',
    },
    {
      deviceId: 'bergen',
      name: 'Bergen',
      address: '192.0.2.11',
      port: 3842,
      identity: 'address_only',
      state: 'no_answer',
      verdict: 'error',
      reason: "Nothing answered at the peer's address on the local network.",
      attempts: 2,
    },
  ],
};

/** Answers the campaigns with one that ended without passing. */
export async function stubCampaigns(page: Page): Promise<void> {
  await page.route('**/api/v1/campaigns**', async (route) => {
    const { tests: _tests, devices: _devices, ...summary } = CAMPAIGN;
    const one = new URL(route.request().url()).pathname.endsWith(CAMPAIGN.id);
    await route.fulfill({ json: one ? CAMPAIGN : { campaigns: [summary], limit: 100 } });
  });
}
