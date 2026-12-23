/**
 * @fileoverview Stem - Path Check Definitions
 * @description Help content for the UDP path checks.
 */

import type { TestHelp } from '../types';

export const pathCheckTests: Record<string, TestHelp> = {
  pathcheck_throughput: {
    id: 'pathcheck_throughput',
    name: 'Path Throughput Check, UDP',
    standard: 'Your limits',
    category: 'Path (UDP)',
    summary:
      'Checks that the path carries a target rate, with UDP frames the size of a TCP segment.',
    techDesc:
      'Offers the target rate and measures how much comes back, the baseline RTT, and whether the receive window allows the target on this path. The formulas come from RFC 6349, but no TCP connection is opened, so this does not measure what a TCP transfer achieves.',
    laymanDesc:
      'Sends data at the speed you expect from the connection and checks that it arrives.',
    whenNotToUse: 'Measuring what a TCP transfer achieves',
    parameters: [
      {
        name: 'Target Rate',
        setting: 'pathCheck.targetRateMbps',
        type: 'number (Mbps)',
        defaultValue: '100',
        required: false,
        techDesc: 'Payload rate to offer and to reach; 0 is what the line carries',
        laymanDesc: 'The speed you expect from the connection',
      },
      {
        name: 'Min RTT',
        setting: 'pathCheck.minRTTMs',
        type: 'number (milliseconds)',
        defaultValue: '0',
        required: false,
        techDesc: 'Lowest baseline RTT that passes; 0 for no lower limit',
        laymanDesc: 'A shorter trip than this means it is not the path you meant to test',
      },
      {
        name: 'Max RTT',
        setting: 'pathCheck.maxRTTMs',
        type: 'number (milliseconds)',
        defaultValue: '100',
        required: false,
        techDesc: 'Highest baseline RTT that passes',
        laymanDesc: 'The longest a trip there and back may take',
      },
      {
        name: 'Receive Window',
        setting: 'pathCheck.rwndSize',
        type: 'integer (bytes)',
        defaultValue: '65535',
        required: false,
        techDesc:
          'TCP receive window of one connection; judged against the target rate and the RTT',
        laymanDesc: 'How much data a computer lets the sender have on the way',
      },
      {
        name: 'Streams',
        setting: 'pathCheck.parallelStreams',
        type: 'integer (1-64)',
        defaultValue: '1',
        required: false,
        techDesc: 'Connections sharing the path, each with its own window',
        laymanDesc: 'How many transfers run side by side',
      },
      {
        name: 'Segment Size',
        setting: 'pathCheck.mss',
        type: 'integer (bytes)',
        defaultValue: '1460',
        required: false,
        techDesc: 'Payload of each frame, 536 to 8960 bytes',
        laymanDesc: 'How much data each packet carries',
      },
      {
        name: 'Duration',
        setting: 'pathCheck.duration',
        type: 'integer (seconds)',
        defaultValue: '30',
        required: false,
        techDesc: 'Time at the target rate',
        laymanDesc: 'How long to run the test',
      },
    ],
    metrics: [
      {
        name: 'Delivered Rate',
        unit: 'Mbps',
        goodRange: 'At least 90% of the target',
        badMeaning: 'The path does not carry the rate',
      },
      {
        name: 'Window Limit',
        unit: 'Mbps',
        goodRange: 'At least 90% of the target',
        badMeaning: 'A TCP sender with this window could not reach the target on this path',
      },
      {
        name: 'Frames Delivered',
        unit: 'percentage',
        goodRange: 'At least 95%',
        badMeaning: 'Lost frames would be retransmitted by TCP',
      },
    ],
    passCriteria: 'Rate, delivery, baseline RTT and window are all within their limits',
    failMeaning:
      'The path lost too much, was too slow or too long, or the window is too small for it',
    examples: [
      {
        desc: 'Check a path at 100 Mbps',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t pathcheck_throughput',
        output: 'Verdict: pass',
      },
    ],
    tips: ['The rate is payload: a 100 Mbps Ethernet link carries at most 94.9 Mbps of it'],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc6349.html', 'pathcheck_rtt', 'rfc2544_throughput'],
  },

  pathcheck_rtt: {
    id: 'pathcheck_rtt',
    name: 'Path RTT Check, UDP',
    standard: 'Your limits',
    category: 'Path (UDP)',
    summary:
      "Checks the path's baseline round-trip time, with UDP frames the size of a TCP segment.",
    techDesc:
      'Times every frame of a light load. The minimum is the baseline RTT, which must be within its limits. The formulas come from RFC 6349, but no TCP connection is opened, so this does not measure what a TCP transfer achieves.',
    laymanDesc: 'Measures how long a trip there and back takes when the path is quiet.',
    whenNotToUse: 'Finding the slowest link or the path MTU, which this test does not do',
    parameters: [],
    metrics: [],
    passCriteria: 'The baseline RTT is within its limits',
    failMeaning: 'The baseline RTT is outside its limits',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc6349.html', 'pathcheck_throughput'],
  },
};
