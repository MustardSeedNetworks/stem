/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * DeviceList — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface DeviceList {
  devices: SavedDevice[];
  limit: number;
}
export interface SavedDevice {
  name: string;
  address: string;
  port: number;
  id: string;
  createdAt: string;
  updatedAt: string;
  pairing?: DevicePairing;
}
export interface DevicePairing {
  fingerprint?: string;
  damaged?: boolean;
}
