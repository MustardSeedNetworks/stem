/**
 * Mixed-size streams: RFC 2544 IMIX and Y.1564 EMIX.
 *
 * A mix is a list of frame sizes with integer weights, sent as one stream in
 * that ratio and measured after the fixed sizes. The bounds mirror
 * IMIX_MAX_ENTRIES, IMIX_MAX_WEIGHT and IMIX_MAX_FRAME_SIZE in
 * include/rfc2544.h, which Go holds in modtypes; the daemon re-checks every
 * one, so these only keep the form from sending a mix it would refuse.
 */
import type { FrameMixEntry } from '../types/generated/stats';
import { MIN_EXTENDED_FRAME_SIZE } from './frameSizes';

export type { FrameMixEntry };

export const MAX_FRAME_MIX_ENTRIES = 16;
export const MAX_FRAME_MIX_WEIGHT = 1000;
export const MAX_FRAME_MIX_SIZE = 9216;
export const MIN_FRAME_MIX_SIZE = 64;

/** Simple IMIX: seven 64-byte frames, four of 570 and one of 1518 in every twelve. */
export const SIMPLE_IMIX: readonly FrameMixEntry[] = [
  { size: 64, weight: 7 },
  { size: 570, weight: 4 },
  { size: 1518, weight: 1 },
];

/**
 * The EMIX editor's starting point: Simple IMIX's ratio with 128-byte small
 * frames, because 64 bytes cannot hold the Y.1564 payload.
 */
export const DEFAULT_EMIX: readonly FrameMixEntry[] = [
  { size: 128, weight: 7 },
  { size: 570, weight: 4 },
  { size: 1518, weight: 1 },
];

/** The RFC 2544 and Y.1564 tests that can measure a mix; the rest refuse one. */
const FRAME_MIX_TESTS = new Set([
  'rfc2544_throughput',
  'rfc2544_latency',
  'y1564',
  'y1564_config',
  'y1564_perf',
]);

export function supportsFrameMix(testType: string): boolean {
  return FRAME_MIX_TESTS.has(testType);
}

interface SweepConfigs {
  rfc2544: { frameSizes: readonly number[]; imix?: readonly FrameMixEntry[] };
  y1564: { frameSizes: readonly number[]; emix?: readonly FrameMixEntry[] };
}

/**
 * The selected sweep tests that would have nothing of the operator's to
 * measure: no fixed size ticked, and no mix they can run. The daemon would run
 * them at its default size, which the operator never chose, so Run stays off.
 * MEF tests take their sizes from the Y.1564 form but never its EMIX.
 */
export function testsWithoutFrameSize(
  selectedTests: readonly string[],
  configs: SweepConfigs,
): string[] {
  return selectedTests.filter((testType) => {
    let sweep: { frameSizes: readonly number[]; mix?: readonly FrameMixEntry[] };
    if (testType.startsWith('rfc2544')) {
      sweep = { frameSizes: configs.rfc2544.frameSizes, mix: configs.rfc2544.imix };
    } else if (testType.startsWith('y1564') || testType.startsWith('mef')) {
      sweep = { frameSizes: configs.y1564.frameSizes, mix: configs.y1564.emix };
    } else {
      return false;
    }
    return sweep.frameSizes.length === 0 && !(sweep.mix && supportsFrameMix(testType));
  });
}

/** The weighted mean frame size, in bytes. */
export function frameMixMean(mix: readonly FrameMixEntry[]): number {
  let bytes = 0;
  let frames = 0;
  for (const entry of mix) {
    bytes += entry.size * entry.weight;
    frames += entry.weight;
  }
  return frames === 0 ? 0 : bytes / frames;
}

/** Why a mix would be refused, as a `settings.testConfig.frameMix.errors` key. */
export type FrameMixError = 'count' | 'size' | 'emixSize' | 'weight' | 'duplicate';

export function frameMixError(
  mix: readonly FrameMixEntry[],
  minSize: number,
): FrameMixError | undefined {
  if (mix.length === 0 || mix.length > MAX_FRAME_MIX_ENTRIES) return 'count';
  const seen = new Set<number>();
  for (const { size, weight } of mix) {
    if (!Number.isInteger(size) || size < MIN_FRAME_MIX_SIZE || size > MAX_FRAME_MIX_SIZE) {
      return 'size';
    }
    if (size < minSize) return minSize === MIN_EXTENDED_FRAME_SIZE ? 'emixSize' : 'size';
    if (!Number.isInteger(weight) || weight < 1 || weight > MAX_FRAME_MIX_WEIGHT) return 'weight';
    if (seen.has(size)) return 'duplicate';
    seen.add(size);
  }
  return;
}
