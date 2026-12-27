/**
 * Valibot schemas for the test-configuration forms. The range of each number is
 * in setting_limits.json, which the daemon checks its requests with too; here are
 * the frame sizes and the rules between fields.
 */
import * as v from 'valibot';
import { frameMixError } from '../forms/frameMix';
import { MIN_EXTENDED_FRAME_SIZE } from '../forms/frameSizes';
import { limitedNumbers } from './settingLimits';

// =============================================================================
// Reusable field schemas
// =============================================================================

/** Standard Ethernet frame size: 64-9000 bytes (jumbo). */
const FrameSizeSchema = v.pipe(
  v.number('Frame size must be a number'),
  v.integer('Frame size must be an integer'),
  v.minValue(64, 'Frame size must be at least 64 bytes'),
  v.maxValue(9000, 'Frame size must be at most 9000 bytes'),
);

/**
 * A mixed-size stream (IMIX/EMIX). The editor shows why a mix is refused; this
 * keeps a refused one out of the run config.
 */
const frameMixSchema = (minSize: number) =>
  v.optional(
    v.pipe(
      v.array(v.object({ size: v.number(), weight: v.number() })),
      v.check((mix) => frameMixError(mix, minSize) === undefined, 'The mix is not valid'),
    ),
  );

/**
 * A sweep needs something to measure: a fixed size, a mix, or both. With
 * only a mix the run is the mixed stream alone.
 */
const hasSizesOrMix = (frameSizes: readonly number[], mix: unknown): boolean =>
  frameSizes.length > 0 || mix !== undefined;

// =============================================================================
// RFC 2544 — throughput, latency, frame-loss, back-to-back
// =============================================================================

export const RFC2544ConfigSchema = v.pipe(
  v.object({
    ...limitedNumbers('rfc2544'),
    frameSizes: v.array(FrameSizeSchema),
    imix: frameMixSchema(64),
  }),
  v.forward(
    v.check(
      (c) => hasSizesOrMix(c.frameSizes, c.imix),
      'Select at least one frame size or set an IMIX',
    ),
    ['frameSizes'],
  ),
);

// =============================================================================
// RFC 2889 — LAN switch benchmarking
// =============================================================================

export const RFC2889ConfigSchema = v.object({
  ...limitedNumbers('rfc2889'),
  frameSize: FrameSizeSchema,
});

// =============================================================================
// Path checks — UDP frames the size of a TCP segment
// =============================================================================

export const RFC6349ConfigSchema = v.object(limitedNumbers('rfc6349'));

// =============================================================================
// Two-way — a rate and an allowed loss for each direction
// =============================================================================

export const TwoWayConfigSchema = v.object({
  ...limitedNumbers('twoWay'),
  frameSize: FrameSizeSchema,
});

export const PathCheckConfigSchema = v.pipe(
  v.object(limitedNumbers('pathCheck')),
  // Forwarded onto a field, like every cross-field rule here: the resolver drops
  // an issue with no path, so the form would refuse the value and say nothing.
  v.forward(
    v.check((c) => c.minRTTMs <= c.maxRTTMs, 'Minimum RTT must be ≤ maximum RTT'),
    ['minRTTMs'],
  ),
);

// =============================================================================
// TrafficGen — custom traffic generation
// =============================================================================

export const TrafficGenConfigSchema = v.object({
  ...limitedNumbers('trafficGen'),
  frameSize: FrameSizeSchema,
});

// =============================================================================
// TSN — Time-Sensitive Networking
// =============================================================================

export const TSNConfigSchema = v.pipe(
  v.object({
    ...limitedNumbers('tsn'),
    frameSize: FrameSizeSchema,
  }),
  v.forward(
    v.check(
      (c) => c.maxMeanDeviationNs <= c.maxLatencyNs,
      'Max mean deviation must be ≤ max latency',
    ),
    ['maxMeanDeviationNs'],
  ),
);

// =============================================================================
// Y.1564 / MEF — service activation
// =============================================================================

export const Y1564ConfigSchema = v.pipe(
  v.object({
    ...limitedNumbers('y1564'),
    policing: v.boolean(),
    frameSizes: v.array(FrameSizeSchema),
    emix: frameMixSchema(MIN_EXTENDED_FRAME_SIZE),
  }),
  v.forward(
    v.check(
      (c) => c.fdvThreshold <= c.fdThreshold,
      'Frame Delay Variation threshold must be ≤ Frame Delay threshold',
    ),
    ['fdvThreshold'],
  ),
  v.forward(
    v.check(
      (c) => hasSizesOrMix(c.frameSizes, c.emix),
      'Select at least one frame size or set an EMIX',
    ),
    ['frameSizes'],
  ),
);

// =============================================================================
// UDP probe — round-trip delay and loss
// =============================================================================

export const ProbeConfigSchema = v.object({
  ...limitedNumbers('probe'),
  frameSize: FrameSizeSchema,
});
