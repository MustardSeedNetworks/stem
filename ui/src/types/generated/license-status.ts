/**
 * AUTO-GENERATED FILE. DO NOT EDIT BY HAND.
 *
 * Regenerate with: `npm run gen-types` (or `make schema && npm run gen-types`
 * after Go DTO changes). The schema source of truth lives at
 * docs/schemas/api/; the Go DTO source lives at internal/api/.
 */
/**
 * LicenseStatus — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.
 */
export interface LicenseStatus {
  activated: boolean;
  isTrialMode: boolean;
  tier: number;
  tierName: string;
  daysRemaining: number;
  term?: 'active' | 'ending' | 'last_days' | 'expired';
  trialAvailable: boolean;
  features: string[];
  deviceHash: string;
  platform?: string;
  licenseKey?: string;
  expiresAt?: string;
  message?: string;
  hint?: string;
  reason?:
    | 'malformed'
    | 'bad_signature'
    | 'unsupported_version'
    | 'wrong_product'
    | 'unknown_tier'
    | 'code_mismatch'
    | 'expired'
    | 'withdrawn'
    | 'trial_used'
    | 'wrong_device'
    | 'newer_version'
    | 'no_machine_id'
    | 'machine_id_unreadable'
    | 'no_machine_guid'
    | 'no_platform_uuid'
    | 'trial_ended'
    | 'trial_start'
    | 'unreadable'
    | 'not_in_force'
    | 'unavailable';
  saved: boolean;
}
