/** Devices and campaigns as the daemon answers them, for the Campaigns page's tests. */
import type { Campaign, CampaignDevice } from '../lib/campaigns';
import type { InterfaceInfo } from '../types/api';

export const saved = (id: string, name: string, host: number) => ({
  id,
  name,
  address: `192.0.2.${host}`,
  port: 3842,
  createdAt: '2026-12-22T10:00:00Z',
  updatedAt: '2026-12-22T10:00:00Z',
});

export function outcome(id: string, device: Partial<CampaignDevice>): CampaignDevice {
  return {
    deviceId: id,
    name: id,
    address: '192.0.2.1',
    port: 3842,
    identity: 'address_only',
    state: 'tested',
    attempts: 1,
    ...device,
  };
}

export function campaign(id: string, overrides: Partial<Campaign> = {}): Campaign {
  return {
    id,
    status: 'completed',
    verdict: 'pass',
    startAt: '2026-12-22T22:00:00Z',
    interface: 'eth0',
    deviceCount: 1,
    startedBy: 'admin',
    stemVersion: '0.56.0',
    stemCommit: 'abcdef0',
    tests: [],
    devices: [outcome('Oslo', { verdict: 'pass' })],
    ...overrides,
  };
}

export const eth0 = (mbps?: number): InterfaceInfo[] => [
  {
    name: 'eth0',
    mac: '',
    speed: 0,
    approved: true,
    ...(mbps === undefined ? {} : { linkSpeed: { mbps, source: 'reported' } }),
  } as InterfaceInfo,
];
