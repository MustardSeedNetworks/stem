/**
 * The saved reflectors (GET /api/v1/devices): a name and an address each, kept
 * by the daemon, so every browser sees the same ones. A probe says whether
 * something at the address returned test frames, never which machine did.
 */
import { authFetch } from '../stores/auth-store';
import type { Device, DeviceList } from '../types/generated/device-list';
import type { DeviceProbe } from '../types/generated/device-probe';
import { throwIfFailed } from './apiError';

export type { Device, DeviceList, DeviceProbe };

export const DEVICES_ENDPOINT = '/api/v1/devices';
export const DEVICES_QUERY_KEY = ['devices'] as const;

/** The licence feature that saving and probing a device needs. */
export const DEVICES_FEATURE = 'campaigns';

/** What an operator enters for a device. */
export type DeviceTarget = Pick<Device, 'name' | 'address' | 'port'>;

const pathOf = (id: string): string => `${DEVICES_ENDPOINT}/${encodeURIComponent(id)}`;

export async function fetchDevices(signal?: AbortSignal): Promise<DeviceList> {
  const response = await throwIfFailed(await authFetch(DEVICES_ENDPOINT, signal ? { signal } : {}));
  return (await response.json()) as DeviceList;
}

/** Saves a new device, or what was entered for the one with this `id`. */
export async function saveDevice(target: DeviceTarget, id?: string): Promise<void> {
  await throwIfFailed(
    await authFetch(id === undefined ? DEVICES_ENDPOINT : pathOf(id), {
      method: id === undefined ? 'POST' : 'PUT',
      body: JSON.stringify(target),
    }),
  );
}

export async function removeDevice(id: string): Promise<void> {
  await throwIfFailed(await authFetch(pathOf(id), { method: 'DELETE' }));
}

export async function probeDevice(id: string, interfaceName: string): Promise<DeviceProbe> {
  const response = await throwIfFailed(
    await authFetch(`${pathOf(id)}/probe`, {
      method: 'POST',
      body: JSON.stringify({ interface: interfaceName }),
    }),
  );
  return (await response.json()) as DeviceProbe;
}
