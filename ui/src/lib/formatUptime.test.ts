import { describe, expect, it } from 'vitest';
import { formatUptime } from './formatUptime';

describe('formatUptime', () => {
  it.each([
    [0, '00:00:00'],
    [59, '00:00:59'],
    [3661, '01:01:01'],
    [360_000, '100:00:00'],
  ])('formats %i seconds as %s', (seconds, want) => {
    expect(formatUptime(seconds)).toBe(want);
  });
});
