/** What each RFC 2544 test runs, for the form's estimate; as in the daemon's rfc2544Seconds. */

interface TrialSettings {
  duration: number;
  warmup: number;
  trials: number;
  resolution: number;
  stepSize: number;
}

/** A burst of up to two seconds and its rest, for about eight sizes. */
const BURST_SEARCH_SECONDS = 8 * 3;
const OVERLOAD_SECONDS = 60;
const RESET_WAIT_SECONDS = 300;

/**
 * Whether a test runs as often as its trials setting says and averages. The
 * daemon refuses the setting on the others.
 */
export function repeatsTrials(testType: string): boolean {
  return testType === 'rfc2544_back_to_back' || testType === 'rfc2544_system_recovery';
}

/**
 * Whether a test begins with a throughput search and so uses the search's
 * resolution and maximum loss.
 */
export function searchesThroughput(testType: string): boolean {
  return ['rfc2544_throughput', 'rfc2544_system_recovery', 'rfc2544_reset'].includes(testType);
}

/** About how long one frame size of a test takes. */
export function rfc2544Seconds(testType: string, c: TrialSettings): number {
  const trial = c.duration + c.warmup;
  const search = trial * Math.ceil(Math.log2(100 / (c.resolution || 0.1)));
  switch (testType) {
    case 'rfc2544_latency':
      return search + trial;
    case 'rfc2544_frame_loss':
      return trial * (1 + Math.floor(90 / (c.stepSize || 10)));
    case 'rfc2544_back_to_back':
      return c.trials * BURST_SEARCH_SECONDS;
    case 'rfc2544_system_recovery':
      return search + c.trials * (OVERLOAD_SECONDS + c.duration);
    case 'rfc2544_reset':
      return search + RESET_WAIT_SECONDS;
    default:
      return search;
  }
}
