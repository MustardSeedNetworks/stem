/**
 * Pairing a test master with a reflector (ADR-0017). The reflector makes a code,
 * confirmed with the password because it opens a port; the test master keeps it.
 * The daemon answers with the code once, so nothing here stores it.
 */
import { authFetch } from '../stores/auth-store';
import type { PairedReflector } from '../types/generated/paired-reflector';
import type { ReflectorPairing } from '../types/generated/reflector-pairing';
import type { ReflectorPairingCode } from '../types/generated/reflector-pairing-code';
import { throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

export const REFLECTOR_PAIRING_ENDPOINT = '/api/v1/reflector/pairing';
export const PAIRED_REFLECTOR_ENDPOINT = '/api/v1/reflector/paired';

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

export async function readPairedReflector(): Promise<PairedReflector> {
  const response = await throwIfFailed(await authFetch(PAIRED_REFLECTOR_ENDPOINT));
  return (await response.json()) as PairedReflector;
}

/** Confirmed with the password: it decides which device the results are about. */
export async function pairWithReflector(code: string, password: string): Promise<PairedReflector> {
  const headers = await stepUpHeaders(password);
  const response = await throwIfFailed(
    await authFetch(PAIRED_REFLECTOR_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify({ code }),
      headers,
    }),
  );
  return (await response.json()) as PairedReflector;
}

export async function forgetReflector(): Promise<PairedReflector> {
  const response = await throwIfFailed(
    await authFetch(PAIRED_REFLECTOR_ENDPOINT, { method: 'DELETE' }),
  );
  return (await response.json()) as PairedReflector;
}
