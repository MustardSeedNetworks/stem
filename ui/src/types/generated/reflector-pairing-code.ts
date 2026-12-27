/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * ReflectorPairingCode — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface ReflectorPairingCode {
  code: string;
  pairing: ReflectorPairing;
}
export interface ReflectorPairing {
  paired: boolean;
  since?: string;
  fingerprint?: string;
  maxMbps?: number;
  restored?: boolean;
  unreadable?: boolean;
  port: number;
  twoWay?: 'ending' | 'restart';
  firewall: FirewallCommand[];
  session?: PairedSession;
}
export interface FirewallCommand {
  tool: string;
  command: string;
}
export interface PairedSession {
  peer: string;
  test: string;
  startedAt: string;
  endsAt: string;
}
