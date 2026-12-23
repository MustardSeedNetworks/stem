/**
 * @fileoverview Stem - Custom Traffic Generation Test Definitions
 * @description Help content for custom traffic generation tests.
 */

import type { TestHelp } from '../types';

export const customTests: Record<string, TestHelp> = {
  custom_stream: {
    id: 'custom_stream',
    name: 'Custom Traffic Stream',
    standard: 'N/A',
    category: 'Traffic generator',
    summary: 'Sends one stream at the frame size, rate and time you set.',
    techDesc: `Sends one stream of frames of one size at a steady rate to the reflector and
counts what comes back. It measures the rate sent and the loss, and has no limits to pass.`,
    laymanDesc: `Puts a steady load of your choice on the network, for when the standard
tests don't fit.`,
    whenNotToUse: `• Use standard tests (RFC 2544, Y.1564) when applicable
• For certification or compliance testing`,
    parameters: [
      {
        name: 'Frame Size',
        setting: 'trafficGen.frameSize',
        type: 'integer (bytes)',
        defaultValue: '1518',
        required: false,
        techDesc: 'Ethernet frame size in bytes (at least 70)',
        laymanDesc: 'Size of each packet to generate',
      },
      {
        name: 'Rate Percent',
        setting: 'trafficGen.ratePct',
        type: 'float (percentage)',
        defaultValue: '100.0',
        required: false,
        techDesc: 'Traffic rate as percentage of line rate',
        laymanDesc: 'How fast to send traffic (100% = maximum speed)',
      },
      {
        name: 'Duration',
        setting: 'trafficGen.duration',
        type: 'integer (seconds)',
        defaultValue: '60',
        required: false,
        techDesc: 'Duration of traffic generation',
        laymanDesc: 'How long to generate traffic',
      },
      {
        name: 'Warmup',
        setting: 'trafficGen.warmup',
        type: 'integer (seconds)',
        defaultValue: '2',
        required: false,
        techDesc: 'Warmup period before measurements',
        laymanDesc: 'Time to stabilize before counting',
      },
      {
        name: 'Stream ID',
        setting: 'trafficGen.streamId',
        type: 'integer',
        defaultValue: '1',
        required: false,
        techDesc: 'Unique identifier for this traffic stream',
        laymanDesc: 'Label for tracking this traffic',
      },
    ],
    metrics: [
      {
        name: 'Tx Rate',
        unit: 'Mbps',
        goodRange: 'Matches configured rate',
        badMeaning: 'Unable to achieve requested rate',
      },
      {
        name: 'Tx Packets',
        unit: 'count',
        goodRange: 'Stable count increase',
        badMeaning: 'Transmission issues',
      },
      {
        name: 'Rx Packets',
        unit: 'count',
        goodRange: 'Matches Tx when looped back',
        badMeaning: 'Packet loss detected',
      },
    ],
    passCriteria: 'None: the test has no limits',
    failMeaning: 'Unable to generate or receive traffic',
    examples: [
      {
        desc: 'Custom stream with default settings (set rate, frame size and duration in the test configuration form)',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t custom_stream',
      },
    ],
    tips: ['Monitor receiver to verify packet delivery'],
    seeAlso: [
      'https://www.rfc-editor.org/rfc/rfc2544.html',
      'rfc2544_throughput',
      'rfc2544_back_to_back',
    ],
  },
};
