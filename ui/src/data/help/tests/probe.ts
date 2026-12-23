/**
 * @fileoverview Stem - UDP Probe Definition
 * @description Help content for the UDP probe.
 */

import type { TestHelp } from '../types';

export const probeTests: Record<string, TestHelp> = {
  udp_probe: {
    id: 'udp_probe',
    name: 'UDP Probe',
    standard: 'None',
    category: 'UDP probe',
    summary: 'Measures round-trip delay and loss with a light stream of UDP frames.',
    techDesc:
      'Sends a set number of UDP frames, one at each interval, and times those that come back. They are not Ethernet OAM frames (ITU-T G.8013/Y.1731), so they cannot test a MEP.',
    laymanDesc:
      'Sends a few small messages to the other end and times how long each takes to come back.',
    whenNotToUse: 'Ethernet OAM, or one-way delay',
    parameters: [
      {
        name: 'Count',
        setting: 'probe.count',
        type: 'integer (1-10000)',
        defaultValue: '10',
        required: false,
        techDesc: 'Frames to send',
        laymanDesc: 'How many messages to send',
      },
      {
        name: 'Interval',
        setting: 'probe.intervalMs',
        type: 'integer (milliseconds)',
        defaultValue: '100',
        required: false,
        techDesc: 'Time between frames',
        laymanDesc: 'How long to wait between messages',
      },
      {
        name: 'Frame Size',
        setting: 'probe.frameSize',
        type: 'integer (bytes)',
        defaultValue: '128',
        required: false,
        techDesc: 'Ethernet frame size, at least 70 bytes',
        laymanDesc: 'How big each message is',
      },
    ],
    metrics: [],
    passCriteria: 'None: the probe has no limits, so it gives no pass or fail',
    failMeaning: 'An error means that nothing came back',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc768.html', 'rfc2544_latency'],
  },
};
