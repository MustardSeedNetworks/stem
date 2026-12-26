import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * A test type as its picker names it (settings.tests.*), with its standard in
 * front where the picker's heading would have said it.
 */
const NAMES: Readonly<Record<string, readonly [key: string, standard?: string]>> = {
  rfc2544_throughput: ['rfc2544.throughput', 'RFC 2544'],
  rfc2544_latency: ['rfc2544.latency', 'RFC 2544'],
  rfc2544_frame_loss: ['rfc2544.frameLoss', 'RFC 2544'],
  rfc2544_back_to_back: ['rfc2544.backToBack', 'RFC 2544'],
  rfc2544_system_recovery: ['rfc2544.systemRecovery', 'RFC 2544'],
  rfc2544_reset: ['rfc2544.reset', 'RFC 2544'],
  y1564_config: ['y1564.config', 'Y.1564'],
  y1564_perf: ['y1564.performance', 'Y.1564'],
  y1564: ['y1564.full', 'Y.1564'],
  mef_config: ['mef.config'],
  mef_perf: ['mef.performance'],
  mef: ['mef.full'],
  rfc2889_forwarding: ['rfc2889.forwarding', 'RFC 2889'],
  rfc2889_broadcast: ['rfc2889.broadcast', 'RFC 2889'],
  rfc6349_throughput: ['rfc6349.throughput', 'RFC 6349'],
  two_way_throughput: ['twoWay.throughput'],
  pathcheck_throughput: ['pathCheck.throughput'],
  pathcheck_rtt: ['pathCheck.rtt'],
  udp_probe: ['probe.probe'],
  tsn_latency: ['tsn.latency', 'TSN'],
  custom_stream: ['trafficgen.stream'],
};

/** Names a test; one this version does not have reads as its type. */
export function useTestName(): (testType: string) => string {
  const { t } = useTranslation('settings');
  return useCallback(
    (testType: string): string => {
      const entry = NAMES[testType];
      if (entry === undefined) {
        return testType;
      }
      const [key, standard] = entry;
      const name = t(`tests.${key}.name` as never);
      return standard === undefined ? name : `${standard}: ${name}`;
    },
    [t],
  );
}
