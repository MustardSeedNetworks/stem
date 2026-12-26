/**
 * @fileoverview Stem - Help Content Categories
 * @description Test category definitions for the WebUI help system.
 */

import type { Category } from './types';

// Test Categories
export const categories: Record<string, Category> = {
  rfc2544: {
    id: 'rfc2544',
    name: 'RFC 2544',
    fullName: 'Benchmarking Methodology for Network Interconnect Devices',
    summary: 'The standard tests for measuring raw network equipment performance.',
    description: `RFC 2544 defines benchmarking methodology for network devices.
These tests measure fundamental performance characteristics: throughput, latency,
frame loss, and burst handling. Use these tests for equipment validation and comparison.`,
    tests: [
      'rfc2544_throughput',
      'rfc2544_latency',
      'rfc2544_frame_loss',
      'rfc2544_back_to_back',
      'rfc2544_system_recovery',
      'rfc2544_reset',
    ],
    whenToUse: 'Equipment benchmarking, performance validation, comparing vendors',
  },
  y1564: {
    id: 'y1564',
    name: 'Y.1564',
    fullName: 'Ethernet Service Activation Test Methodology',
    summary: 'The carrier standard for turning up ethernet services.',
    description: `ITU-T Y.1564 defines the methodology for activating and validating
carrier ethernet services. These tests verify that a service meets its SLA parameters
at progressive load levels and over extended duration.`,
    tests: ['y1564_config', 'y1564_perf', 'y1564'],
    whenToUse: 'Carrier service activation, SLA validation, service acceptance',
  },
  rfc2889: {
    id: 'rfc2889',
    name: 'RFC 2889',
    fullName: 'Benchmarking Methodology for LAN Switching Devices',
    summary: 'Throughput and forwarding rates between two switch ports, and of broadcast frames.',
    description: `RFC 2889 extends RFC 2544 for LAN switches. Stem measures the throughput and
forwarding rates between two ports, for unicast and broadcast frames. The tests that need three or four ports, for
address caching, address learning and congestion control, are not available.`,
    tests: ['rfc2889_forwarding', 'rfc2889_broadcast'],
    whenToUse: 'Checking a switch between two ports',
  },
  rfc6349: {
    id: 'rfc6349',
    name: 'RFC 6349',
    fullName: 'Framework for TCP Throughput Testing',
    summary: 'What TCP achieves on a path, with the operating system at both ends.',
    description: `RFC 6349 measures a path the way applications use it, over TCP. It compares a
transfer with the best the slowest link could do, and shows whether loss, queueing
or a small window held it back. Both ends run Stem and are paired.`,
    tests: ['rfc6349_throughput'],
    whenToUse: 'Finding out what file transfers and applications can really achieve',
  },
  pathcheck: {
    id: 'pathcheck',
    name: 'Path (UDP)',
    fullName: 'Path Checks with UDP Frames',
    summary: "Checks of a path's rate, delay and loss against your limits.",
    description: `These tests send UDP frames the size of a TCP segment and compare the rate that
comes back, the round-trip time and the receive window with your limits. They use
formulas from RFC 6349 but open no TCP connection, so they do not measure what a
TCP transfer achieves.`,
    tests: ['pathcheck_throughput', 'pathcheck_rtt', 'two_way_throughput'],
    whenToUse: 'Checking that a WAN path carries its rate, and that TCP windows suit it',
  },
  probe: {
    id: 'probe',
    name: 'UDP probe',
    fullName: 'Round-Trip Delay and Loss, UDP Probe',
    summary: 'Round-trip delay and loss with a light stream of UDP frames.',
    description: `The probe sends UDP frames to the reflector and times them. It is not Ethernet
OAM (ITU-T G.8013/Y.1731) and cannot test a MEP.`,
    tests: ['udp_probe'],
    whenToUse: 'Checking reachability, and round-trip delay without loading the link',
  },
  mef: {
    id: 'mef',
    name: 'MEF',
    fullName: 'Metro Ethernet Forum Service Tests',
    summary: 'Checks a carrier ethernet service against your delay and loss limits.',
    description: `MEF (Metro Ethernet Forum) defines specifications for carrier ethernet services.
These tests check a service's mean frame delay, frame delay range and frame loss, the
metrics of MEF 48.1, up to its CIR and against your limits. They do not test bandwidth
profiles or classes of service.`,
    tests: ['mef_config', 'mef_perf', 'mef'],
    whenToUse: 'Checking a carrier ethernet service at its CIR',
  },
  tsn: {
    id: 'tsn',
    name: 'TSN',
    fullName: 'Time-Sensitive Networking',
    summary:
      'Round-trip latency, mean deviation and loss against the limits of a time-sensitive network.',
    description: `Time-Sensitive Networking (IEEE 802.1) bounds how long a frame may take. This
test sends frames through the network to a reflector and back, and compares their
round-trip latency, its mean deviation and frame loss with your limits. It does not measure 802.1Qbv gate
times or 802.1AS clock synchronization.`,
    tests: ['tsn_latency'],
    whenToUse: 'Checking the delay of industrial automation and automotive Ethernet links',
  },
  trafficgen: {
    id: 'trafficgen',
    name: 'Traffic generator',
    fullName: 'Custom Traffic Generation',
    summary: 'Generate custom traffic patterns for specialized testing scenarios.',
    description: `Traffic generation tools for creating custom test patterns.
Use these when standard tests (RFC 2544, Y.1564) don't cover your specific
requirements. Supports burst mode, VLAN tagging, and controlled rates.`,
    tests: ['custom_stream'],
    whenToUse: 'Custom stress testing, QoS validation, network diagnostics',
  },
};
