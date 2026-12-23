/**
 * @fileoverview Stem - TSN Test Definitions
 * @description Help content for the Time-Sensitive Networking latency test.
 */

import type { TestHelp } from '../types';

export const tsnTests: Record<string, TestHelp> = {
  tsn_latency: {
    id: 'tsn_latency',
    name: 'TSN Round-Trip Latency Test',
    standard: 'Your limits',
    category: 'TSN',
    summary: 'Measures round-trip latency, its mean deviation and frame loss against your limits.',
    techDesc:
      'Sends frames at 50% of line rate to the reflector and times each round trip. It does not measure 802.1Qbv gate times or 802.1AS clock synchronization: that needs a NIC with a PTP hardware clock and hardware receive timestamps at the receiving end of the scheduled link, synchronized to the switch, and its gate schedule.',
    laymanDesc:
      'Checks that every trip there and back is fast enough, and about as long as the rest.',
    whenNotToUse: 'Checking a gate schedule or PTP synchronization',
    parameters: [
      {
        name: 'Duration',
        setting: 'tsn.duration',
        type: 'integer (seconds)',
        defaultValue: '60',
        required: false,
        techDesc: 'Length of the measured part of the test',
        laymanDesc: 'How long to run the test',
      },
      {
        name: 'Warmup',
        setting: 'tsn.warmup',
        type: 'integer (seconds)',
        defaultValue: '5',
        required: false,
        techDesc: 'Traffic sent before measuring starts',
        laymanDesc: 'Time to let the network settle before measuring',
      },
      {
        name: 'Frame Size',
        setting: 'tsn.frameSize',
        type: 'integer (bytes)',
        defaultValue: '128',
        required: false,
        techDesc: 'Ethernet frame size of the test traffic',
        laymanDesc: 'Size of test packets',
      },
      {
        name: 'Max Latency',
        setting: 'tsn.maxLatencyNs',
        type: 'integer (nanoseconds)',
        defaultValue: '1000000',
        required: false,
        techDesc: 'Highest round-trip latency that passes',
        laymanDesc: 'Longest allowed trip there and back (in billionths of a second)',
      },
      {
        name: 'Max Mean Deviation',
        setting: 'tsn.maxMeanDeviationNs',
        type: 'integer (nanoseconds)',
        defaultValue: '100000',
        required: false,
        techDesc: 'Highest average distance of a latency from the mean latency',
        laymanDesc: 'How much the trip time may vary',
      },
      {
        name: 'Max Loss',
        setting: 'tsn.maxLossPct',
        type: 'number (percent)',
        defaultValue: '0',
        required: false,
        techDesc: 'Highest share of frames that may be lost; 0 allows none',
        laymanDesc: 'How many messages may go missing',
      },
    ],
    metrics: [
      {
        name: 'Maximum Latency',
        unit: 'nanoseconds',
        goodRange: 'Within the limit',
        badMeaning: 'At least one frame took too long',
      },
      {
        name: 'Mean Deviation',
        unit: 'nanoseconds',
        goodRange: 'Within the limit',
        badMeaning: 'The delay varies too much',
      },
      {
        name: 'Frame Loss',
        unit: 'percent',
        goodRange: 'Within the limit',
        badMeaning: 'Frames did not come back',
      },
    ],
    passCriteria: 'Maximum latency, mean deviation and frame loss are all within their limits',
    failMeaning:
      'A frame took longer than the limit, the delay varied more than the limit, or too many frames were lost',
    examples: [
      {
        desc: 'Round-trip latency test',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t tsn_latency',
        output: 'Verdict: pass',
      },
    ],
    tips: ['The latency is a round trip: set the limit to the delay both ways, plus the reflector'],
    seeAlso: ['https://1.ieee802.org/tsn/', 'rfc2544_latency'],
  },
};
