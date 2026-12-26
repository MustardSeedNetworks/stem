import { describe, expect, it } from 'vitest';
import {
  asksTooMuch,
  carriedMbps,
  highestSegmentMbps,
  highestServiceMbps,
  isAbove,
  offeredServiceMbps,
  probeMbps,
  shownMbps,
} from './linkLimits';

const fits = {
  y1564: { cir: 100, frameSizes: [1518] },
  pathCheck: { targetRateMbps: 100, mss: 1460 },
  rfc6349: { bottleneckMbps: 0 },
  trafficGen: { ratePct: 100 },
  probe: { frameSize: 128, intervalMs: 100 },
  twoWay: { upMbps: 900, downMbps: 900, frameSize: 1518 },
};

describe('what a link carries', () => {
  // The daemon's own figures (internal/api/cir_line_rate_test.go).
  it.each([
    [[1518], '986.99'],
    [[1518, 128], '864.86'],
  ])('a 1 Gbps link carries frames of %j at %s Mbps', (frameSizes, shown) => {
    expect(shownMbps(highestServiceMbps({ mbps: 1000 }, { frameSizes }, ['y1564_config']))).toBe(
      shown,
    );
  });

  it('counts a mix by its mean, for the tests that send one', () => {
    const emix = [
      { size: 128, weight: 1 },
      { size: 512, weight: 1 },
    ];
    expect(shownMbps(highestServiceMbps({ mbps: 1000 }, { frameSizes: [], emix }, ['y1564']))).toBe(
      '941.17',
    );
    expect(highestServiceMbps({ mbps: 1000 }, { frameSizes: [1518], emix }, ['mef'])).toBeCloseTo(
      986.996,
    );
  });

  it('adds the steps above the CIR', () => {
    const service = { cir: 100, eir: 50, frameSizes: [1518] };
    expect(offeredServiceMbps(service, ['y1564_config'])).toBe(150);
    expect(offeredServiceMbps({ ...service, policing: true }, ['y1564_config'])).toBe(162.5);
    expect(offeredServiceMbps({ ...service, eir: 0, policing: true }, ['y1564'])).toBe(125);
    expect(offeredServiceMbps(service, ['mef_config'])).toBe(100);
  });

  it.each([1000, 2500, 10000, 25000])('a rate of exactly what %d Mbps carries fits', (link) => {
    const highest = highestSegmentMbps({ mbps: link }, 1460);
    expect(isAbove(highest * 0.9999, highest)).toBe(false);
    expect(isAbove(highest, highest)).toBe(false);
    expect(isAbove(highest * 1.0001, highest)).toBe(true);
  });

  it('counts a probe frame and its gap', () => {
    expect(probeMbps(1518, 1)).toBeCloseTo(12.304);
  });
});

describe('a VLAN tag', () => {
  it('takes four bytes of every frame away from the test', () => {
    const vlan = { mbps: 1000, tagBytes: 4 };
    expect(carriedMbps(vlan, 64)).toBeCloseTo((1000 * 84) / 88);
    expect(highestServiceMbps(vlan, { frameSizes: [128] }, ['mef'])).toBeCloseTo(842.105);
    expect(highestSegmentMbps(vlan, 1460)).toBeCloseTo((1000 * 1460) / 1542);
  });
});

describe('asksTooMuch', () => {
  it.each([
    ['y1564_config', { y1564: { cir: 990, frameSizes: [1518] } }],
    ['mef_perf', { y1564: { cir: 990, frameSizes: [1518] } }],
    ['pathcheck_throughput', { pathCheck: { targetRateMbps: 960, mss: 1460 } }],
    ['rfc6349_throughput', { rfc6349: { bottleneckMbps: 1001 } }],
    ['custom_stream', { trafficGen: { ratePct: 101 } }],
    ['two_way_throughput', { twoWay: { upMbps: 990, downMbps: 5, frameSize: 1518 } }],
    ['two_way_throughput', { twoWay: { upMbps: 5, downMbps: 990, frameSize: 1518 } }],
  ])('%s above a 1 Gbps link', (test, config) => {
    expect(asksTooMuch([test], fits, { mbps: 1000 })).toBe(false);
    expect(asksTooMuch([test], { ...fits, ...config }, { mbps: 1000 })).toBe(true);
    // Another test's settings do not matter.
    expect(asksTooMuch(['rfc2544_throughput'], { ...fits, ...config }, { mbps: 1000 })).toBe(false);
  });

  it('holds probes to a slow link', () => {
    const probe = { frameSize: 1518, intervalMs: 1 };
    expect(asksTooMuch(['udp_probe'], { ...fits, probe }, { mbps: 10 })).toBe(true);
  });
});
