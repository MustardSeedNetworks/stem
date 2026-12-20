import { describe, expect, it } from 'vitest';
import {
  DEFAULT_EMIX,
  frameMixError,
  frameMixMean,
  MAX_FRAME_MIX_ENTRIES,
  SIMPLE_IMIX,
  supportsFrameMix,
} from './frameMix';
import { MIN_EXTENDED_FRAME_SIZE } from './frameSizes';

describe('frameMix', () => {
  it('gives Simple IMIX its 353.83-byte mean', () => {
    expect(frameMixMean(SIMPLE_IMIX)).toBeCloseTo(4246 / 12, 10);
  });

  it('keeps the EMIX starting point above the Y.1564 minimum', () => {
    expect(frameMixError(DEFAULT_EMIX, MIN_EXTENDED_FRAME_SIZE)).toBeUndefined();
  });

  it.each([
    ['Simple IMIX for RFC 2544', SIMPLE_IMIX, 64, undefined],
    ['Simple IMIX as EMIX', SIMPLE_IMIX, MIN_EXTENDED_FRAME_SIZE, 'emixSize'],
    ['an empty mix', [], 64, 'count'],
    [
      'too many sizes',
      Array.from({ length: MAX_FRAME_MIX_ENTRIES + 1 }, (_, i) => ({ size: 100 + i, weight: 1 })),
      64,
      'count',
    ],
    ['a size below 64', [{ size: 63, weight: 1 }], 64, 'size'],
    ['a size above 9216', [{ size: 9217, weight: 1 }], 64, 'size'],
    ['a fractional size', [{ size: 100.5, weight: 1 }], 64, 'size'],
    ['a zero weight', [{ size: 100, weight: 0 }], 64, 'weight'],
    ['a weight above 1000', [{ size: 100, weight: 1001 }], 64, 'weight'],
    [
      'a repeated size',
      [
        { size: 100, weight: 1 },
        { size: 100, weight: 2 },
      ],
      64,
      'duplicate',
    ],
  ])('judges %s', (_name, mix, minSize, want) => {
    expect(frameMixError(mix, minSize)).toBe(want);
  });

  it('lets only throughput, latency and Y.1564 measure a mix', () => {
    expect(supportsFrameMix('rfc2544_throughput')).toBe(true);
    expect(supportsFrameMix('y1564_config')).toBe(true);
    expect(supportsFrameMix('rfc2544_back_to_back')).toBe(false);
    expect(supportsFrameMix('mef')).toBe(false);
  });
});
