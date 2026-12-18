/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * HostReadiness — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface HostReadiness {
  items: Item[];
}
export interface Item {
  id: 'power_saving' | 'realtime_refused' | 'memlock_low' | 'unprivileged_container' | 'interrupt_coalescing';
  interface?: string;
  microseconds?: number;
  detail: string;
}
