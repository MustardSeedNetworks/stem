import { describe, expect, it } from 'vitest';
import { rfc2544Seconds } from './rfc2544Estimate';

describe('rfc2544Seconds', () => {
  const c = { duration: 10, warmup: 2, trials: 3, resolution: 0.1, stepSize: 10 };

  // The same table as the daemon's TestRFC2544SecondsFollowsWhatEachTestRuns.
  it.each([
    ['rfc2544_throughput', 120],
    ['rfc2544_latency', 132],
    ['rfc2544_frame_loss', 120],
    ['rfc2544_back_to_back', 72],
    ['rfc2544_system_recovery', 330],
    ['rfc2544_reset', 420],
  ])('%s takes about %i s a frame size', (testType, seconds) => {
    expect(rfc2544Seconds(testType, c)).toBe(seconds);
  });

  // The form recalculates while a field is being retyped and is empty.
  it('estimates from the defaults while a step is blank', () => {
    const blank = { ...c, resolution: 0, stepSize: 0 };
    expect(rfc2544Seconds('rfc2544_throughput', blank)).toBe(120);
    expect(rfc2544Seconds('rfc2544_frame_loss', blank)).toBe(120);
  });
});
