/**
 * @fileoverview Stem - Help Content Tutorials
 * @description Tutorial definitions for the WebUI help system.
 */

import type { Tutorial } from './types';

export const tutorials: Record<string, Tutorial> = {
  quickstart: {
    id: 'quickstart',
    title: 'Quick Start Guide',
    duration: '5 min',
    level: 'Beginner',
    description: 'Get started with your first network test in 5 minutes.',
    steps: [
      {
        title: 'Check System Requirements',
        content: `Before you begin, make sure you have:
- A Linux system (kernel 5.x+ for best performance)
- Two network interfaces (or one plus a remote reflector)`,
        command: 'uname -r',
        expected: '5.x.x or higher',
        tip: 'Linux 5.9 or later lets the reflector use XDP, its fastest packet path',
      },
      {
        title: 'Find Your Network Interfaces',
        content:
          'List available network interfaces. Look for interfaces that are UP and have a cable connected.',
        command: 'ip link show',
        expected: 'List of interfaces with state UP',
      },
      {
        title: 'Start the Reflector',
        content:
          'On the far-end device, open the Reflector page, choose the interface and select Start Reflector. It echoes back all received test traffic. The first time, Stem asks for your password to approve the interface.',
        expected: 'Reflector running on the interface you chose',
        tip: 'The Reflector page shows the packet path it reached and, if it is not XDP, why',
      },
      {
        title: 'Run Your First Test',
        content:
          'On the tester side, open Tests > Throughput (RFC 2544), choose the interface, enter the reflector’s address and run the throughput test.',
        expected: 'Test completes with throughput results',
      },
      {
        title: 'View Results',
        content:
          'The test will display results showing maximum throughput for each frame size. Congratulations - you have completed your first network test!',
        tip: 'Use --json for machine-readable results',
      },
    ],
  },
  reflector: {
    id: 'reflector',
    title: 'Setting Up Packet Reflection',
    duration: '10 min',
    level: 'Beginner',
    description: 'Learn how to set up packet reflectors for network testing.',
    steps: [
      {
        title: 'Understanding Packet Reflection',
        content: `Packet reflection returns received frames back to the sender, enabling round-trip measurements. The reflector picks its packet path itself:

- XDP: the fastest path, used whenever the host allows it
- AF_PACKET: standard Linux sockets, used when XDP is unavailable`,
      },
      {
        title: 'Basic Reflector Setup',
        content:
          'Open the Reflector page, choose the interface that receives the test traffic and select Start Reflector.',
        expected: 'Reflector running on the interface you chose',
      },
      {
        title: 'Check the Packet Path',
        content:
          'While the reflector runs, the Reflector page shows its packet path. XDP is the fastest; when the reflector falls back to AF_PACKET, the page says why, and the Host readiness card lists what on this host adds latency.',
        expected: 'Packet path: XDP',
        tip: 'Settings > Interfaces shows the same packet path under the reflector’s interface',
      },
      {
        title: 'Profile-Based Reflection',
        content:
          'Reflector profiles configure which test signatures to respond to. Choose the profile on the Reflector page before you start; All answers every signature.',
        expected: 'Reflector with all signatures enabled',
      },
    ],
  },
  rfc2544: {
    id: 'rfc2544',
    title: 'RFC 2544 Testing Deep Dive',
    duration: '20 min',
    level: 'Intermediate',
    description: 'Master RFC 2544 benchmark tests for network equipment.',
    steps: [
      {
        title: 'Understanding RFC 2544',
        content: `RFC 2544 defines standard benchmarks for network devices:

- Throughput: Maximum speed without loss
- Latency: Round-trip delay at specified rate
- Frame Loss: Loss percentage vs offered load
- Back-to-Back: Maximum burst capacity
- System Recovery: Recovery after overload
- Reset: Device restart time`,
      },
      {
        title: 'Throughput Testing',
        content:
          'Throughput finds the maximum rate with 0% packet loss using binary search. Run it from Tests > Throughput (RFC 2544).',
        expected: 'Throughput results for each frame size',
        tip: 'Standard frame sizes: 64, 128, 256, 512, 1024, 1280, 1518 bytes',
      },
      {
        title: 'Latency Testing',
        content:
          'Latency measures round-trip time at a specified offered load. It is on the same page as throughput.',
        expected: 'Min/avg/max latency per frame size',
      },
      {
        title: 'Frame Loss Testing',
        content:
          'Frame loss measures packet loss at various load percentages. It is on the same page as throughput.',
        expected: 'Loss percentage at each load level',
      },
      {
        title: 'Custom Frame Sizes',
        content: 'Set the frame sizes to test in the test’s configuration before you run it.',
        expected: 'Results for specified frame sizes only',
      },
      {
        title: 'Interpreting Results',
        content: `Good RFC 2544 results typically show:
- Throughput: >95% of line rate
- Latency: <1ms for LAN equipment
- Frame Loss: 0% at rated throughput
- Back-to-Back: Large burst capacity

Poor results indicate equipment limitations, configuration issues, or network problems.`,
      },
    ],
  },
  y1564: {
    id: 'y1564',
    title: 'Y.1564 Service Activation',
    duration: '15 min',
    level: 'Intermediate',
    description: 'Learn carrier ethernet service activation testing with Y.1564.',
    steps: [
      {
        title: 'Understanding Y.1564',
        content: `Y.1564 (EtherSAM) is the carrier standard for turning up ethernet services. It validates that a service meets its SLA by testing at progressive load levels.

The test has two phases:
1. Configuration Test: Quick validation at 25/50/75/100% of CIR
2. Performance Test: Extended duration at full CIR`,
      },
      {
        title: 'Know Your Service Parameters',
        content: `Before testing, gather from your service contract:
- CIR: Committed Information Rate (guaranteed speed)
- EIR: Excess Information Rate (burst speed above CIR)
- CBS: Committed Burst Size
- FD: Maximum Frame Delay
- FDV: Maximum Frame Delay Variation (jitter)
- FLR: Maximum Frame Loss Ratio`,
      },
      {
        title: 'Run Configuration Test',
        content:
          'Open Tests > Service activation (Y.1564), enter the CIR from your contract and run the configuration test. It validates the service at each CIR step.',
        expected: 'PASS at all four CIR levels',
      },
      {
        title: 'Run Performance Test',
        content:
          'After the configuration test passes, set the duration to 15 minutes and run the performance test.',
        expected: 'Sustained performance for 15 minutes',
      },
      {
        title: 'Full SAC Test',
        content: 'The full Y.1564 test runs both phases in sequence.',
        expected: 'Service Activation Complete',
      },
    ],
  },
  troubleshoot: {
    id: 'troubleshoot',
    title: 'Troubleshooting Test Failures',
    duration: '15 min',
    level: 'Advanced',
    description: 'Diagnose and fix common network testing problems.',
    steps: [
      {
        title: 'Interface Not Approved',
        content:
          'Stem sends test traffic only on interfaces an administrator has approved. Choose Approve beside the error, or open Settings > Daemon > Interfaces, and confirm with your password.',
        tip: 'The installed service already has raw socket access, so it needs no other permission',
      },
      {
        title: 'Interface Not Found',
        content: 'Verify the interface exists and is up.',
        command: 'ip link show eth0',
        expected: 'Interface details with state UP',
        tip: 'If the state is DOWN, check the cable and the host’s network settings',
      },
      {
        title: 'No Response from Reflector',
        content: `If tests fail with "no response", check:
1. Reflector is running on the remote end
2. Network path is connected
3. Firewalls allow the test traffic`,
        command: 'ping <reflector-ip>',
        expected: 'Ping responses',
      },
      {
        title: 'Poor Performance',
        content: `If throughput is lower than expected:
1. Check the link speed in Settings > Interfaces
2. Check the packet path on the Reflector page: AF_PACKET is slower than XDP
3. Check the Host readiness card on the Reflector page`,
        expected: 'Expected link speed and packet path XDP',
      },
      {
        title: 'Reflector Not Using XDP',
        content:
          'The reflector falls back to AF_PACKET by itself when XDP is unavailable, and the Reflector page names the reason: an unprivileged container, a missing capability, a kernel older than 5.9, a driver that refused XDP, an interface already using XDP, or a memory-lock limit that is too low.',
        tip: 'Hover the reason on the Reflector page for the full explanation',
      },
    ],
  },
  results: {
    id: 'results',
    title: 'Interpreting Test Results',
    duration: '10 min',
    level: 'Beginner',
    description: 'Understand what your test results mean and what to do about them.',
    steps: [
      {
        title: 'Reading Throughput Results',
        content: `Throughput is reported as a percentage of line rate.

Excellent: >95% - Equipment/network performing well
Good: 80-95% - Acceptable, minor overhead
Concerning: 60-80% - Investigate bottleneck
Poor: <60% - Significant problem`,
      },
      {
        title: 'Reading Latency Results',
        content: `Latency is reported in milliseconds.

LAN equipment: <1ms expected
Metro area: 5-20ms typical
Wide area: varies by distance

High jitter (variation) matters more than latency for real-time applications.`,
      },
      {
        title: 'Understanding Frame Loss',
        content: `Frame loss should be 0% at rated throughput.

0%: Perfect - service meets commitment
0.001-0.1%: May be acceptable for some applications
>0.1%: Problematic - investigate cause`,
      },
      {
        title: 'Export and Compare',
        content:
          'Open Results, select a run and choose Export JSON or Export CSV for trending and comparison.',
        expected: 'JSON file for processing',
        tip: 'Compare baseline vs. current to spot degradation',
      },
    ],
  },
};
