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
    summary: 'Tests specifically for switch/bridge performance characteristics.',
    description: `RFC 2889 extends RFC 2544 for testing LAN switches. These tests
measure switch-specific characteristics like forwarding rate across multiple ports,
MAC address table capacity, learning rate, and congestion handling.`,
    tests: [
      'rfc2889_forwarding',
      'rfc2889_caching',
      'rfc2889_learning',
      'rfc2889_broadcast',
      'rfc2889_congestion',
    ],
    whenToUse: 'Switch validation, data center planning, MAC table capacity verification',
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
    tests: ['pathcheck_throughput', 'pathcheck_rtt'],
    whenToUse: 'Checking that a WAN path carries its rate, and that TCP windows suit it',
  },
  y1731: {
    id: 'y1731',
    name: 'Y.1731',
    fullName: 'OAM Functions and Mechanisms for Ethernet Networks',
    summary: 'Operations, Administration, and Maintenance for carrier ethernet.',
    description: `ITU-T Y.1731 defines OAM functions for monitoring and maintaining
ethernet services. These tools provide in-service monitoring capabilities including
delay measurement, loss measurement, and connectivity verification.`,
    tests: ['y1731_delay', 'y1731_loss', 'y1731_slm', 'y1731_loopback'],
    whenToUse: 'Production monitoring, SLA verification, fault isolation',
  },
  mef: {
    id: 'mef',
    name: 'MEF',
    fullName: 'Metro Ethernet Forum Service Tests',
    summary: 'Industry standard tests for carrier ethernet services.',
    description: `MEF (Metro Ethernet Forum) defines service specifications and
testing methodologies for carrier ethernet. These tests validate services against
MEF specifications including bandwidth profiles and Class of Service.`,
    tests: ['mef_config', 'mef_perf', 'mef'],
    whenToUse: 'MEF service validation, multi-CoS testing, carrier acceptance',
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
