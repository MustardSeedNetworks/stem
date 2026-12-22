/**
 * @fileoverview Stem - RFC 2889 Test Definitions
 * @description Help content for the RFC 2889 tests.
 */

import type { TestHelp } from '../types';

export const rfc2889Tests: Record<string, TestHelp> = {
  rfc2889_forwarding: {
    id: 'rfc2889_forwarding',
    name: 'Two-Port Forwarding Test',
    standard: 'RFC 2889 Section 5.1.4',
    category: 'RFC 2889',
    summary: 'Measures how fast a switch moves frames between two of its ports.',
    techDesc:
      'Searches for the throughput, the highest rate without loss, then offers the full line rate and measures the rate frames come back at. Each frame crosses the switch twice, so a loss may be on either pass. The RFC 2889 tests that need three or four ports are not available.',
    laymanDesc:
      'Sends data through a switch from one port to another, faster and faster, and finds the point where the switch starts to drop some of it.',
    whenNotToUse: 'Measuring what a switch carries with every port busy',
    parameters: [
      {
        name: 'Acceptable Loss',
        setting: 'rfc2889.acceptableLoss',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Loss a trial may have and still count towards the throughput; RFC 2889 uses 0',
        laymanDesc: 'How much missing data to put up with',
      },
    ],
    metrics: [],
    passCriteria: 'A rate was found that the switch forwards within the acceptable loss',
    failMeaning: 'The switch lost frames at every rate tried',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2889.html', 'rfc2544_throughput'],
  },
  rfc2889_broadcast: {
    id: 'rfc2889_broadcast',
    name: 'Broadcast Forwarding Test',
    standard: 'RFC 2889 Section 5.10',
    category: 'RFC 2889',
    summary: 'Measures how fast a switch forwards broadcast frames, and how long one takes.',
    techDesc:
      'Sends every frame to the broadcast address, with the same search as the two-port forwarding test, then ten single frames for the latency. The reflector answers each broadcast with a unicast frame, so a loss may be of either. It answers broadcasts only for the test master it is paired with, so pair them first.',
    laymanDesc:
      'Sends messages meant for everyone through a switch, faster and faster, and finds the point where it starts to drop some.',
    whenNotToUse:
      'A network that carries other traffic: every device on it receives every frame of this test',
    parameters: [
      {
        name: 'Acceptable Loss',
        setting: 'rfc2889.acceptableLoss',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Loss a trial may have and still count towards the throughput; RFC 2889 uses 0',
        laymanDesc: 'How much missing data to put up with',
      },
    ],
    metrics: [],
    passCriteria: 'A rate was found that the switch forwards within the acceptable loss',
    failMeaning: 'The switch lost frames at every rate tried, or limits broadcast traffic',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2889.html', 'rfc2889_forwarding'],
  },
};
