/**
 * @fileoverview buildTestConfig — which configuration block reaches the daemon.
 * @description The mapping from a test type to its config block decides what
 *              the daemon is actually told to run. A wrong entry does not
 *              fail: it silently measures something other than what the
 *              operator selected, with plausible-looking numbers. Every
 *              registered prefix is pinned here for that reason.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license Proprietary
 */

import { describe, expect, it } from 'vitest';
import { defaultPathCheckConfig } from '../components/PathCheckConfigForm';
import { defaultProbeConfig } from '../components/ProbeConfigForm';
import { defaultRFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultRFC2889Config } from '../components/RFC2889ConfigForm';
import { defaultRFC6349Config } from '../components/RFC6349ConfigForm';
import { defaultTrafficGenConfig } from '../components/TrafficGenConfigForm';
import { defaultTSNConfig } from '../components/TSNConfigForm';
import { defaultY1564Config } from '../components/Y1564ConfigForm';
import { SIMPLE_IMIX } from '../forms/frameMix';
import { buildTestConfig } from './useTestExecution';

const configs = {
  rfc2544: defaultRFC2544Config,
  rfc2889: defaultRFC2889Config,
  pathCheck: defaultPathCheckConfig,
  rfc6349: defaultRFC6349Config,
  y1564: defaultY1564Config,
  probe: defaultProbeConfig,
  tsn: defaultTSNConfig,
  trafficGen: defaultTrafficGenConfig,
};

describe('buildTestConfig', () => {
  it.each([
    ['rfc2544_back_to_back', 'rfc2544'],
    ['rfc2544_system_recovery', 'rfc2544'],
    ['rfc2889_forwarding', 'rfc2889'],
    ['rfc6349_throughput', 'rfc6349'],
    ['pathcheck_throughput', 'pathCheck'],
    ['y1564_config', 'y1564'],
    ['udp_probe', 'probe'],
    ['tsn_latency', 'tsn'],
  ])('sends %s under the %s block', (testType, expectedKey) => {
    const built = buildTestConfig(testType, configs);

    expect(built).toBeDefined();
    expect(Object.keys(built ?? {})).toEqual([expectedKey]);
    expect((built as Record<string, unknown>)[expectedKey]).toEqual(
      configs[expectedKey as keyof typeof configs],
    );
  });

  // The daemon refuses a number of trials on a test that does not repeat.
  it.each(['rfc2544_throughput', 'rfc2544_latency', 'rfc2544_frame_loss', 'rfc2544_reset'])(
    'sends %s its settings without the trials',
    (testType) => {
      const { trials: _trials, ...settings } = configs.rfc2544;

      expect(buildTestConfig(testType, configs)).toEqual({ rfc2544: settings });
    },
  );

  it.each(['mef_config', 'mef_perf', 'mef', 'y1564_perf'])(
    'sends %s the service without the rates above its CIR',
    (testType) => {
      const built = buildTestConfig(testType, configs);
      const { eir: _eir, policing: _policing, ...service } = configs.y1564;

      expect(Object.keys(built ?? {})).toEqual(['y1564']);
      expect((built as Record<string, unknown>).y1564).toEqual(service);
    },
  );

  it('sends custom_stream under trafficGen rather than by prefix', () => {
    const built = buildTestConfig('custom_stream', configs);

    expect(Object.keys(built ?? {})).toEqual(['trafficGen']);
    expect((built as Record<string, unknown>).trafficGen).toBe(configs.trafficGen);
  });

  it('sends no config for a type it does not recognise', () => {
    expect(buildTestConfig('reflect', configs)).toBeUndefined();
    expect(buildTestConfig('', configs)).toBeUndefined();
  });

  // The daemon refuses a mix on a test that cannot measure one, so selecting
  // IMIX must not fail the back-to-back step beside the throughput step.
  it.each([
    ['rfc2544_throughput', true],
    ['rfc2544_latency', true],
    ['rfc2544_frame_loss', false],
    ['rfc2544_back_to_back', false],
  ])('sends IMIX to %s: %s', (testType, carries) => {
    const withMix = { ...configs, rfc2544: { ...defaultRFC2544Config, imix: [...SIMPLE_IMIX] } };
    const block = buildTestConfig(testType, withMix)?.rfc2544 as Record<string, unknown>;

    expect('imix' in block).toBe(carries);
    expect(block.frameSizes).toEqual(defaultRFC2544Config.frameSizes);
  });

  it.each([
    ['y1564', true],
    ['y1564_perf', true],
    ['mef_config', false],
  ])('sends EMIX to %s: %s', (testType, carries) => {
    const emix = [{ size: 128, weight: 3 }];
    const withMix = { ...configs, y1564: { ...defaultY1564Config, emix } };
    const block = buildTestConfig(testType, withMix)?.y1564 as Record<string, unknown>;

    expect(block.emix).toEqual(carries ? emix : undefined);
  });

  // A prefix match must not be so loose that one standard claims another's
  // test: rfc2544 and rfc2889 share three characters.
  it('does not let one standard claim another by prefix', () => {
    const built = buildTestConfig('rfc2889_forwarding', configs);

    expect(Object.keys(built ?? {})).toEqual(['rfc2889']);
  });
});
