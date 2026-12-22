import { describe, expect, it } from 'vitest';
import { type TestGroup, testsInGroups } from './testGroups';

const selection = [
  'rfc2544_throughput',
  'y1564_config',
  'mef',
  'custom_stream',
  'y1731_delay',
  'tsn_latency',
  'rfc2889_forwarding',
  'pathcheck_throughput',
];

describe('testsInGroups', () => {
  const cases: { groups: TestGroup[]; want: string[] }[] = [
    { groups: ['rfc2544'], want: ['rfc2544_throughput'] },
    { groups: ['y1564'], want: ['y1564_config', 'mef'] },
    { groups: ['trafficgen'], want: ['custom_stream'] },
    { groups: ['y1731'], want: ['y1731_delay'] },
    {
      groups: ['rfc2889', 'pathCheck', 'tsn'],
      want: ['tsn_latency', 'rfc2889_forwarding', 'pathcheck_throughput'],
    },
  ];

  it.each(cases)('keeps only $groups, in selection order', ({ groups, want }) => {
    expect(testsInGroups(groups, selection)).toEqual(want);
  });

  it('returns nothing when none of the groups is selected', () => {
    expect(testsInGroups(['y1731'], ['rfc2544_throughput'])).toEqual([]);
  });
});
