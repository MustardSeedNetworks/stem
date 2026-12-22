/** The host interfaces the daemon can test on, and the one to offer first. */
import { authFetch } from '../stores/auth-store';
import type { InterfaceInfo } from '../types/api';
import { throwIfFailed } from './apiError';

export const INTERFACES_ENDPOINT = '/api/v1/interfaces';

export async function fetchInterfaces(signal?: AbortSignal): Promise<InterfaceInfo[]> {
  const response = await throwIfFailed(
    await authFetch(INTERFACES_ENDPOINT, signal ? { signal } : {}),
  );
  return (await response.json()) as InterfaceInfo[];
}

/** The best-scoring approved interface; with none approved, the best there is. */
export function preferredInterface(interfaces: InterfaceInfo[]): InterfaceInfo | undefined {
  const approved = interfaces.filter((iface) => iface.approved);
  return (approved.length > 0 ? approved : interfaces).reduce<InterfaceInfo | undefined>(
    (best, iface) => (best === undefined || iface.score > best.score ? iface : best),
    undefined,
  );
}
