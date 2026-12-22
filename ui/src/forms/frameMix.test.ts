import { describe, expect, it } from 'vitest';
import {
  DEFAULT_EMIX,
  frameMixError,
  frameMixMean,
  MAX_FRAME_MIX_ENTRIES,
  SIMPLE_IMIX,
  supportsFrameMix,
  testsWithoutFrameSize,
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

  const rfc = [
    'rfc2544_throughput',
    'rfc2544_latency',
    'rfc2544_frame_loss',
    'rfc2544_back_to_back',
  ];
  it.each([
    ['fixed sizes run every test', rfc, [64], undefined, [], undefined, []],
    [
      'an IMIX alone runs throughput and latency',
      rfc.slice(0, 2),
      [],
      SIMPLE_IMIX,
      [],
      undefined,
      [],
    ],
    [
      'an IMIX alone leaves frame loss and back-to-back without a size',
      rfc,
      [],
      SIMPLE_IMIX,
      [],
      undefined,
      ['rfc2544_frame_loss', 'rfc2544_back_to_back'],
    ],
    [
      'no size and no mix leaves the test without one',
      rfc.slice(0, 1),
      [],
      undefined,
      [],
      undefined,
      ['rfc2544_throughput'],
    ],
    [
      'an EMIX alone runs Y.1564 but not MEF',
      ['y1564_config', 'mef_49'],
      [],
      undefined,
      [],
      DEFAULT_EMIX,
      ['mef_49'],
    ],
    [
      'tests that are not sweeps are never listed',
      ['y1731_delay', 'tsn_latency'],
      [],
      undefined,
      [],
      undefined,
      [],
    ],
  ] as const)('%s', (_name, selected, rfcSizes, imix, ySizes, emix, want) => {
    expect(
      testsWithoutFrameSize(selected, {
        rfc2544: { frameSizes: rfcSizes, imix },
        y1564: { frameSizes: ySizes, emix },
      }),
    ).toEqual(want);
  });
});
