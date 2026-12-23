import type { Page } from '@playwright/test';
import type { DeviceList } from '../../src/types/generated/device-list';
import type { DeviceProbe } from '../../src/types/generated/device-probe';

const DEVICES: DeviceList = {
  limit: 100,
  devices: [
    {
      id: 'oslo',
      name: 'Oslo',
      address: '192.0.2.10',
      port: 3842,
      createdAt: '2026-12-22T10:00:00Z',
      updatedAt: '2026-12-22T10:00:00Z',
    },
  ],
};

const ANSWERED: DeviceProbe = {
  answer: 'answered',
  framesSent: 5,
  framesReceived: 5,
  rttAvgUs: 312.5,
  probedAt: '2026-12-22T10:00:00Z',
};

/** Answers the device list with one device that answers a probe. */
export async function stubDevices(page: Page): Promise<void> {
  await page.route('**/api/v1/devices**', async (route) => {
    const probed = route.request().url().endsWith('/probe');
    await route.fulfill({ json: probed ? ANSWERED : DEVICES });
  });
}
