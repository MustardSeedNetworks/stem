import type { LicenseStatus } from '../types/generated/license-status';

export type LicenseFeature = NonNullable<LicenseStatus['features']>[number];
export type LicenseReason = NonNullable<LicenseStatus['reason']>;

// A record, so that a reason the daemon gains does not compile until it is here.
const REASONS: Record<LicenseReason, true> = {
  malformed: true,
  bad_signature: true,
  unsupported_version: true,
  wrong_product: true,
  unknown_tier: true,
  code_mismatch: true,
  expired: true,
  withdrawn: true,
  trial_used: true,
  wrong_device: true,
  newer_version: true,
  no_machine_id: true,
  machine_id_unreadable: true,
  no_machine_guid: true,
  no_platform_uuid: true,
  trial_ended: true,
  trial_start: true,
  unreadable: true,
  not_in_force: true,
  unavailable: true,
  not_saved: true,
  saved_with_error: true,
};

/** `value` as a reason this page has sentences for (errors.json, license.reason). */
export function licenseReason(value: unknown): LicenseReason | undefined {
  return typeof value === 'string' && Object.hasOwn(REASONS, value)
    ? (value as LicenseReason)
    : undefined;
}
