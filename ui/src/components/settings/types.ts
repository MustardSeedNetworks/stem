/**
 * Settings Types
 *
 * Shared type definitions for settings components.
 * Aligned with Seed patterns for future profile integration.
 */

import type { ReflectorConfig } from '../../types/generated/reflector-config';

export interface InterfaceInfo {
  name: string;
  mac: string;
  speed: number;
  state: string;
  driver: string;
  physical: boolean;
  xdp: boolean;
  score: number;
  /** Advisory flag from /api/v1/interfaces — up + has IP, not virtual. */
  usable?: boolean;
}

export type OperatingMode = 'reflector' | 'test_master';

/** The daemon's list, through the API schema. */
export type ReflectorProfile = ReflectorConfig['profile'];

/**
 * Shared settings section props.
 */
export interface SettingsSectionProps {
  className?: string;
}
