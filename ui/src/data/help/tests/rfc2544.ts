/**
 * @fileoverview Stem - RFC 2544 Test Definitions
 * @description Help content for RFC 2544 benchmarking tests.
 */

import type { TestHelp } from '../types';

export const rfc2544Tests: Record<string, TestHelp> = {
  rfc2544_throughput: {
    id: 'rfc2544_throughput',
    name: 'Throughput Test',
    standard: 'RFC 2544 Section 26.1',
    category: 'RFC 2544',
    summary: 'Finds the maximum speed your network can handle without dropping packets.',
    techDesc: `The throughput test uses binary search to determine the maximum rate at which
the DUT (Device Under Test) can forward frames without any frame loss. Starting at the
theoretical maximum rate, the test iteratively adjusts the offered load based on whether
frames were lost, converging on the maximum lossless rate.`,
    laymanDesc: `Think of your network like a highway. This test finds out how many cars
(data packets) can travel on it before traffic jams (packet loss) start happening.
It keeps increasing traffic until packets start getting dropped, then backs off to find
the sweet spot.`,
    whenNotToUse: `• If you need latency measurements (use Latency test)
• For TCP application performance (Stem does not measure TCP transfers)
• For switch MAC table testing (use RFC 2889)`,
    parameters: [
      {
        name: 'Frame Sizes',
        setting: 'rfc2544.frameSizes',
        type: 'comma-separated integers',
        defaultValue: '64,128,256,512,1024,1280,1518',
        required: false,
        techDesc: 'Ethernet frame sizes in bytes to test',
        laymanDesc:
          'Different packet sizes to try - small packets stress the network differently than large ones',
      },
      {
        name: 'IMIX',
        setting: 'rfc2544.imix',
        type: 'list of frame size and weight',
        defaultValue: 'none',
        required: false,
        techDesc:
          'One stream of interleaved frame sizes in a fixed ratio, measured after the fixed sizes as one row labelled IMIX with its mean frame size. Simple IMIX is 64:7, 570:4, 1518:1 (mean 353.83 bytes).',
        laymanDesc: 'Real traffic mixes small and large packets; this sends that blend at once',
      },
      {
        name: 'Duration',
        setting: 'rfc2544.duration',
        type: 'integer (seconds)',
        defaultValue: '60',
        required: false,
        techDesc: 'Duration of each trial iteration',
        laymanDesc: 'How long to run each speed test',
      },
      {
        name: 'Resolution',
        setting: 'rfc2544.resolution',
        type: 'float (percentage)',
        defaultValue: '0.1',
        required: false,
        techDesc: 'Binary search resolution as percentage of line rate',
        laymanDesc: 'How precisely to find the maximum speed (smaller = more precise but slower)',
      },
      {
        name: 'Max Loss',
        setting: 'rfc2544.maxLoss',
        type: 'float (percentage)',
        defaultValue: '0.0',
        required: false,
        techDesc: 'Maximum acceptable frame loss percentage',
        laymanDesc: 'How much packet loss is acceptable (0% means no loss allowed)',
      },
      {
        name: 'Warmup',
        setting: 'rfc2544.warmup',
        type: 'integer (seconds)',
        defaultValue: '2',
        required: false,
        techDesc: 'Warmup period before measurements begin',
        laymanDesc: 'Time to let the network stabilize before measuring',
      },
    ],
    metrics: [
      {
        name: 'Max Rate',
        unit: '% of line rate',
        goodRange: '>95% is excellent, >80% is acceptable',
        badMeaning: 'Below 80% indicates a bottleneck or configuration issue',
      },
      {
        name: 'Throughput',
        unit: 'Mbps or Gbps',
        goodRange: 'Close to rated interface speed',
        badMeaning: 'Significantly below rated speed indicates problem',
      },
    ],
    passCriteria: 'Zero frame loss at the reported throughput rate',
    failMeaning: 'Unable to achieve any rate without frame loss',
    examples: [
      {
        desc: 'Basic throughput test',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput',
      },
    ],
    tips: [
      'Run multiple iterations for production validation',
      'Small frames (64 bytes) stress packet processing; large frames test raw bandwidth',
    ],
    seeAlso: [
      'https://www.rfc-editor.org/rfc/rfc2544.html',
      'rfc2544_latency',
      'rfc2544_frame_loss',
      'y1564_config',
    ],
  },

  rfc2544_latency: {
    id: 'rfc2544_latency',
    name: 'Latency Test',
    standard: 'RFC 2544 Section 26.2',
    category: 'RFC 2544',
    summary: 'Measures round-trip delay time for packets at various throughput levels.',
    techDesc: `The latency test measures the time required for a frame to travel from the
originating device through the DUT and back. This is performed at the throughput rate
determined by the throughput test.`,
    laymanDesc: `This test measures "lag" - how long it takes for a message to get from
point A to point B and back. Lower numbers are better:
• Under 1ms: Excellent (good for video calls, gaming)
• 1-10ms: Good for most applications
• Over 50ms: May cause noticeable delays`,
    whenNotToUse: `• If you only need bandwidth measurements
• For packet loss analysis at various rates`,
    parameters: [
      {
        name: 'Duration',
        setting: 'rfc2544.duration',
        type: 'integer (seconds)',
        defaultValue: '120',
        required: false,
        techDesc: 'Test duration for statistical accuracy',
        laymanDesc: 'How long to collect measurements',
      },
    ],
    metrics: [
      {
        name: 'Average Latency',
        unit: 'microseconds',
        goodRange: '<1000µs for most applications',
        badMeaning: 'High latency indicates congestion or distance',
      },
      {
        name: 'Mean Deviation',
        unit: 'microseconds',
        goodRange: '<100µs for voice/video',
        badMeaning: 'The delay varies too much for real-time traffic',
      },
    ],
    passCriteria: 'Latency within acceptable range for application',
    failMeaning: 'Network may not be suitable for latency-sensitive apps',
    examples: [
      {
        desc: 'Basic latency test',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t rfc2544_latency',
      },
    ],
    tips: ['Test at multiple rates to understand how latency changes with load'],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2544.html', 'rfc2544_throughput', 'udp_probe'],
  },

  rfc2544_frame_loss: {
    id: 'rfc2544_frame_loss',
    name: 'Frame Loss Rate Test',
    standard: 'RFC 2544 Section 26.3',
    category: 'RFC 2544',
    summary: 'Measures what percentage of packets are lost at different network speeds.',
    techDesc: `The frame loss rate test determines the percentage of frames not forwarded
by the DUT at various offered loads, starting at 100% and decreasing until zero loss.`,
    laymanDesc: `This test answers: "How many packets get lost as I push more traffic
through the network?" It creates a stress curve showing when loss starts happening.`,
    whenNotToUse: `• For finding maximum lossless rate (use Throughput)
• For latency analysis`,
    parameters: [],
    metrics: [
      {
        name: 'Loss Rate',
        unit: 'percentage',
        goodRange: '0% at operating rate',
        badMeaning: 'Any loss at normal rates is problematic',
      },
    ],
    passCriteria: 'Zero loss at planned operating rate',
    failMeaning: 'Network cannot sustain planned traffic levels',
    examples: [
      {
        desc: 'Frame loss test',
        command: 'stem test -i eth0 --peer 192.0.2.10 -t rfc2544_frame_loss',
      },
    ],
    tips: ['Use results to set traffic engineering thresholds'],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2544.html', 'rfc2544_throughput'],
  },

  rfc2544_back_to_back: {
    id: 'rfc2544_back_to_back',
    name: 'Back-to-Back Frames Test',
    standard: 'RFC 2544 Section 26.4',
    category: 'RFC 2544',
    summary: 'Finds the longest burst of frames that comes back without loss.',
    techDesc: `Sends a burst at line rate with the smallest gaps, lets the device empty its buffers,
and searches for the longest burst that comes back whole, up to two seconds of line rate.
The result is the mean over the trials. If this computer pauses in every try at a long
burst, the result is a lower bound from shorter ones. If it cannot send even a short burst
without a pause, the result says so and gives no burst for the device.
A pause of this computer of up to 1% of the burst is not noticed. For a device that
forwards almost at line rate, the longest burst can then read too high, also where the
result says "at least".`,
    laymanDesc: 'Finds how big a burst of data the equipment can take before it drops some of it.',
    whenNotToUse: '• On a port faster than the computer can fill',
    parameters: [],
    metrics: [
      {
        name: 'Mean Burst',
        unit: 'frames',
        goodRange: 'Informational',
        badMeaning: 'The device drops part of a longer burst',
      },
    ],
    passCriteria: 'None: RFC 2544 sets no limit, so the test gives no pass or fail',
    failMeaning: 'An error means that nothing came back',
    examples: [],
    tips: ['A mean equal to the longest burst tried is a lower bound'],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2544.html', 'rfc2544_throughput'],
  },

  rfc2544_system_recovery: {
    id: 'rfc2544_system_recovery',
    name: 'System Recovery Test',
    standard: 'RFC 2544 Section 26.5',
    category: 'RFC 2544',
    summary: 'Times how long the device keeps losing frames after an overload ends.',
    techDesc: `Finds the throughput, sends 110% of it (or line rate, if lower) for 60 seconds, then
halves that rate without a pause. The time runs to the last frame lost after the change.
The time is good to one gap between frames, so a shorter recovery reads as about 0.
A device that forwards line rate cannot be overloaded from one port.`,
    laymanDesc:
      'Sends too much for a minute, eases off, and measures how long the equipment keeps dropping data.',
    whenNotToUse: '• For sustained overload (use Frame Loss test)',
    parameters: [],
    metrics: [
      {
        name: 'Recovery Time',
        unit: 'milliseconds',
        goodRange: 'Informational',
        badMeaning: 'Frames are still lost after the overload has ended',
      },
    ],
    passCriteria: 'None: RFC 2544 sets no limit, so the test gives no pass or fail',
    failMeaning: 'An error means that no throughput was found or nothing came back',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2544.html', 'rfc2544_throughput', 'rfc2544_reset'],
  },

  rfc2544_reset: {
    id: 'rfc2544_reset',
    name: 'Reset Test',
    standard: 'RFC 2544 Section 26.6',
    category: 'RFC 2544',
    summary: 'Times how long the device stops forwarding when you reset it.',
    techDesc: `Finds the throughput and sends at that rate for up to five minutes while you reset the
device. The time is the longest gap between frames that came back with others lost between
them. A gap under 100 ms is reported but not called a reset.`,
    laymanDesc: 'Restart the equipment during the test to see how long the network is down.',
    whenNotToUse: '• When nobody can reset the device during the run',
    parameters: [],
    metrics: [
      {
        name: 'Reset Time',
        unit: 'milliseconds',
        goodRange: 'Informational',
        badMeaning: 'Forwarding stopped for this long',
      },
    ],
    passCriteria: 'None: RFC 2544 sets no limit, so the test gives no pass or fail',
    failMeaning: 'An error means that no throughput was found or nothing came back',
    examples: [],
    tips: [],
    seeAlso: ['https://www.rfc-editor.org/rfc/rfc2544.html', 'rfc2544_system_recovery'],
  },
};
