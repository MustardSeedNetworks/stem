/**
 * @fileoverview Stem - Two-Way Test Definition
 * @description Help content for the test of both directions at once.
 */

import type { TestHelp } from '../types';

export const twoWayTests: Record<string, TestHelp> = {
  two_way_throughput: {
    id: 'two_way_throughput',
    name: 'Two-Way Throughput Test',
    standard: "Stem's own method",
    category: 'Path (UDP)',
    summary: 'Loads both directions of a path at once, each at its own rate.',
    techDesc:
      'This computer sends UDP frames to the paired reflector, and the reflector sends a stream of its own back at the same time. The first trial has both rates as you enter them. If a direction loses more than you allow, Stem lowers its rate until it holds, while the other direction keeps its load.',
    laymanDesc: 'Checks upload and download at the same time, each at the speed you pay for.',
    whenNotToUse:
      '• Equipment that cannot run Stem: both ends must, and be paired\n• Measuring delay (use the path RTT check)',
    parameters: [
      {
        name: 'Rate to the Reflector',
        setting: 'twoWay.upMbps',
        type: 'number (Mbps)',
        defaultValue: '100',
        required: false,
        techDesc: 'Rate of whole frames; the default is lower on a link that carries less',
        laymanDesc: 'The upload speed you pay for or expect',
      },
      {
        name: 'Rate from the Reflector',
        setting: 'twoWay.downMbps',
        type: 'number (Mbps)',
        defaultValue: '100',
        required: false,
        techDesc: 'Rate of whole frames; the reflector refuses more than its own link carries',
        laymanDesc: 'The download speed you pay for or expect',
      },
      {
        name: 'Loss Allowed to the Reflector',
        setting: 'twoWay.maxLossUpPct',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Frame loss that still passes in this direction',
        laymanDesc: 'How much may get lost on the way there',
      },
      {
        name: 'Loss Allowed from the Reflector',
        setting: 'twoWay.maxLossDownPct',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Frame loss that still passes in this direction',
        laymanDesc: 'How much may get lost on the way back',
      },
      {
        name: 'Frame Size',
        setting: 'twoWay.frameSize',
        type: 'number (bytes)',
        defaultValue: '1518',
        required: false,
        techDesc: 'One size for both directions, 70 bytes or more',
        laymanDesc: 'How big each test message is',
      },
      {
        name: 'Duration',
        setting: 'twoWay.duration',
        type: 'number (seconds)',
        defaultValue: '60',
        required: false,
        techDesc: 'Measured time of each trial; a search takes several trials and at most an hour',
        laymanDesc: 'How long each attempt runs',
      },
    ],
    metrics: [
      {
        name: 'Frame Loss, Each Direction',
        unit: '%',
        goodRange: 'Within the loss you allow',
        badMeaning: 'The path does not carry that rate while the other direction is loaded',
      },
      {
        name: 'Frames Not Sent',
        unit: 'frames',
        goodRange: '0',
        badMeaning: 'That computer is too slow for the rate, so the path was not tested at it',
      },
    ],
    passCriteria:
      'Both directions are within the loss you allow at the rates you entered, in one trial',
    failMeaning: 'At least one direction clearly lost more than you allow at the rate you entered',
    examples: [],
    tips: [
      "Rates count whole frames without preamble and gap. A line's rate is often lower than its link speed",
    ],
    seeAlso: [
      'https://www.rfc-editor.org/rfc/rfc2544.html',
      'rfc6349_throughput',
      'pathcheck_throughput',
    ],
  },
};
