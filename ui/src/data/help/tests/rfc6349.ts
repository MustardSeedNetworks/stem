/**
 * @fileoverview Stem - RFC 6349 Test Definition
 * @description Help content for the TCP throughput test.
 */

import type { TestHelp } from '../types';

export const rfc6349Tests: Record<string, TestHelp> = {
  rfc6349_throughput: {
    id: 'rfc6349_throughput',
    name: 'TCP Throughput Test',
    standard: 'RFC 6349',
    category: 'RFC 6349',
    summary: 'Measures what a real TCP transfer achieves on a path, each way.',
    techDesc:
      "Opens TCP connections to the paired reflector with the operating system's own TCP at both ends. It measures the baseline round trip, sends one way, then the other, and gives the goodput, the transfer time ratio, the TCP efficiency and the buffer delay.",
    laymanDesc:
      'Copies data to the other end and back over a real connection, and compares the time with the best the line could do.',
    whenNotToUse: 'Equipment that cannot run Stem: both ends must, and be paired',
    parameters: [
      {
        name: 'Slowest Link',
        setting: 'rfc6349.bottleneckMbps',
        type: 'number (Mbps)',
        defaultValue: '0',
        required: false,
        techDesc:
          'The rate of the slowest link on the path, or the rate the service is sold at; 0 is the line rate',
        laymanDesc: 'The speed you pay for or expect',
      },
      {
        name: 'TCP Window',
        setting: 'rfc6349.windowBytes',
        type: 'number (bytes)',
        defaultValue: '0',
        required: false,
        techDesc:
          'Receive window and send buffer at both ends, for each stream; 0 leaves them to the operating system',
        laymanDesc: 'How much may be on its way at once',
      },
      {
        name: 'Streams',
        setting: 'rfc6349.streams',
        type: 'number',
        defaultValue: '1',
        required: false,
        techDesc: 'TCP connections at the same time, each way',
        laymanDesc: 'How many transfers run together',
      },
      {
        name: 'Duration',
        setting: 'rfc6349.duration',
        type: 'number (seconds)',
        defaultValue: '31',
        required: false,
        techDesc: 'Each way; RFC 6349 asks for more than 30 seconds',
        laymanDesc: 'How long each half of the test runs',
      },
      {
        name: 'Most Transfer Time Ratio',
        setting: 'rfc6349.maxTransferTimeRatio',
        type: 'number',
        defaultValue: '0',
        required: false,
        techDesc: 'Actual over ideal transfer time that still passes; 0 for no limit',
        laymanDesc: 'How much slower than ideal is acceptable',
      },
      {
        name: 'Least TCP Efficiency',
        setting: 'rfc6349.minEfficiencyPct',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Share of the bytes sent that were not sent again; 0 for no limit',
        laymanDesc: 'How little may be sent twice',
      },
      {
        name: 'Most Buffer Delay',
        setting: 'rfc6349.maxBufferDelayPct',
        type: 'number (percentage)',
        defaultValue: '0',
        required: false,
        techDesc: 'Growth of the round trip under load over the baseline; 0 for no limit',
        laymanDesc: 'How much longer the trip may take when the path is busy',
      },
    ],
    metrics: [],
    passCriteria:
      'Both directions are within every limit you set. Without a limit there is no pass or fail',
    failMeaning: 'The path is slower, loses more or queues more than your limits allow',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc6349.html', 'pathcheck_throughput'],
  },
};
