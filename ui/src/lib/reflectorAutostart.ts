/**
 * Whether the reflector starts with the Stem service, and on which interface
 * with which profile (stem#2353). The daemon keeps it; saving it leaves a
 * running reflector alone.
 */
import { authFetch } from '../stores/auth-store';
import type { ReflectorConfig } from '../types/generated/reflector-config';
import { throwIfFailed } from './apiError';

export const REFLECTOR_CONFIG_ENDPOINT = '/api/v1/reflector/config';
export const REFLECTOR_AUTOSTART_ENDPOINT = '/api/v1/reflector/autostart';

export type AutostartRequest =
  | { enabled: false }
  | { enabled: true; interface: string; profile: string };

export async function readReflectorConfig(): Promise<ReflectorConfig> {
  const response = await throwIfFailed(await authFetch(REFLECTOR_CONFIG_ENDPOINT));
  return (await response.json()) as ReflectorConfig;
}

export async function saveReflectorAutostart(request: AutostartRequest): Promise<ReflectorConfig> {
  const response = await throwIfFailed(
    await authFetch(REFLECTOR_AUTOSTART_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify(request),
    }),
  );
  return (await response.json()) as ReflectorConfig;
}
