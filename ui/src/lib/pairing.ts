/**
 * The reflector's side of pairing (ADR-0017). It makes a code, confirmed with the
 * password because it opens a port; the test master keeps it for the device.
 * The daemon answers with the code once, so nothing here stores it.
 */
import { authFetch } from '../stores/auth-store';
import type { ReflectorPairing } from '../types/generated/reflector-pairing';
import type { ReflectorPairingCode } from '../types/generated/reflector-pairing-code';
import { throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

export const REFLECTOR_PAIRING_ENDPOINT = '/api/v1/reflector/pairing';

export async function readPairing(): Promise<ReflectorPairing> {
  const response = await throwIfFailed(await authFetch(REFLECTOR_PAIRING_ENDPOINT));
  return (await response.json()) as ReflectorPairing;
}

/**
 * Make a code for a test master that reaches this reflector at `host`, and may ask
 * for at most `maxMbps`; 0 is no limit but the line.
 */
export async function makePairingCode(
  host: string,
  maxMbps: number,
  password: string,
): Promise<ReflectorPairingCode> {
  const headers = await stepUpHeaders(password);
  const response = await throwIfFailed(
    await authFetch(REFLECTOR_PAIRING_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify({ host, maxMbps }),
      headers,
    }),
  );
  return (await response.json()) as ReflectorPairingCode;
}

export async function endPairing(): Promise<ReflectorPairing> {
  const response = await throwIfFailed(
    await authFetch(REFLECTOR_PAIRING_ENDPOINT, { method: 'DELETE' }),
  );
  return (await response.json()) as ReflectorPairing;
}

/** These run in a session with a paired reflector (ADR-0017). */
const PAIRED_TESTS = ['rfc2889_broadcast', 'rfc6349_throughput', 'two_way_throughput'];

/** Whether one of the tests runs only with a paired reflector. */
export function needsPairing(tests: readonly string[]): boolean {
  return PAIRED_TESTS.some((id) => tests.includes(id));
}
