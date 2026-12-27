/**
 * What a link carries of each rate a test can be asked for. The daemon refuses a
 * rate above it (internal/api/link_speed.go); these show the limit beside the
 * field and keep Run off before that.
 */
import { type FrameMixEntry, frameMixMean, supportsFrameMix } from '../forms/frameMix';
import { anyUses } from '../forms/testSettings';
import { authFetch } from '../stores/auth-store';
import type { Speed as LinkSpeed } from '../types/generated/interface-info';
import { throwIfFailed } from './apiError';

export const INTERFACE_SPEED_ENDPOINT = '/api/v1/interfaces/speed';

/** Preamble, start of frame and gap: what a frame takes beside its own bytes. */
const WIRE_OVERHEAD = 20;
/** Ethernet, IPv4 and TCP headers without options, and the check sequence. */
const SEGMENT_HEADERS = 58;
/** What a VLAN tag takes of each frame. */
export const TAG_BYTES = 4;
/** So that exactly what the link carries is not "above" it. */
const ROUNDING = 1 + 1e-9;

/** What a link carries, and how much its VLAN tags add to each frame. */
export type TestLink = Pick<LinkSpeed, 'mbps' | 'tagBytes'>;

/** The frames of a TCP transfer without options. */
export const TCP_FRAME_SIZE = 1518;

/** What the link carries of frames of one size, their preamble and gap included. */
export function carriedMbps({ mbps, tagBytes = 0 }: TestLink, frameSize: number): number {
  const wire = frameSize + WIRE_OVERHEAD;
  return (mbps * wire) / (wire + tagBytes);
}

/** Records the speed of an interface's link, or 0 to go by the driver's again. */
export async function enterLinkSpeed(name: string, mbps: number): Promise<LinkSpeed> {
  const response = await throwIfFailed(
    await authFetch(INTERFACE_SPEED_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify({ name, mbps }),
    }),
  );
  return (await response.json()) as LinkSpeed;
}

interface ServiceRates {
  cir: number;
  eir?: number;
  policing?: boolean;
  frameSizes: readonly number[];
  emix?: readonly FrameMixEntry[];
}

/** The highest rate that fits in frames of one size, their preamble and gap not counted. */
export function highestFrameMbps(link: TestLink, frameSize: number): number {
  return (carriedMbps(link, frameSize) * frameSize) / (frameSize + WIRE_OVERHEAD);
}

/** The highest information rate that fits at every selected size: the smallest decides. */
export function highestServiceMbps(
  link: TestLink,
  { frameSizes, emix }: Pick<ServiceRates, 'frameSizes' | 'emix'>,
  tests: readonly string[],
): number {
  const sizes = [...frameSizes];
  if (emix && emix.length > 0 && tests.some(supportsFrameMix)) sizes.push(frameMixMean(emix));
  const smallest = Math.min(...sizes);
  return sizes.length === 0 ? link.mbps : highestFrameMbps(link, smallest);
}

/** The most the selected service tests send: Y.1564 clause 8 has steps above the CIR. */
export function offeredServiceMbps(
  { cir, eir = 0, policing = false }: ServiceRates,
  tests: readonly string[],
): number {
  if (!anyUses(tests, 'eir')) return cir;
  if (!policing) return cir + eir;
  return eir < 0.2 * cir ? 1.25 * cir + eir : cir + 1.25 * eir;
}

/** The most TCP data the link carries in segments of mss bytes, in frames with a VLAN tag or without. */
export function highestSegmentMbps(link: TestLink, mss: number, tagged = false): number {
  const frame = mss + SEGMENT_HEADERS + (tagged ? TAG_BYTES : 0);
  return (carriedMbps(link, frame) * mss) / (frame + WIRE_OVERHEAD);
}

/** What one frame every so many milliseconds takes on the wire. */
export function probeMbps(frameSize: number, intervalMs: number): number {
  return ((frameSize + WIRE_OVERHEAD) * 8) / (intervalMs * 1000);
}

export function isAbove(mbps: number, limit: number): boolean {
  return mbps > limit * ROUNDING;
}

/** A limit as shown: rounded down, so that what is shown always fits. */
export function shownMbps(mbps: number): string {
  return String(Math.floor(mbps * 100 * ROUNDING) / 100);
}

interface RateConfigs {
  y1564: ServiceRates;
  pathCheck: { targetRateMbps: number; mss: number };
  rfc6349: { bottleneckMbps: number };
  twoWay: { upMbps: number; downMbps: number; frameSize: number };
  trafficGen: { ratePct: number };
  probe: { frameSize: number; intervalMs: number };
}

/** Whether a selected test asks for more than the link carries. */
export function asksTooMuch(
  tests: readonly string[],
  configs: RateConfigs,
  link: TestLink,
  tagged = false,
): boolean {
  const service = tests.filter((test) => test.startsWith('y1564') || test.startsWith('mef'));
  const { pathCheck, probe, twoWay } = configs;
  return (
    (service.length > 0 &&
      isAbove(
        offeredServiceMbps(configs.y1564, service),
        highestServiceMbps(link, configs.y1564, service),
      )) ||
    (tests.some((test) => test.startsWith('pathcheck')) &&
      isAbove(pathCheck.targetRateMbps, highestSegmentMbps(link, pathCheck.mss, tagged))) ||
    (tests.includes('rfc6349_throughput') &&
      isAbove(configs.rfc6349.bottleneckMbps, carriedMbps(link, TCP_FRAME_SIZE))) ||
    (tests.includes('two_way_throughput') &&
      isAbove(
        Math.max(twoWay.upMbps, twoWay.downMbps),
        highestFrameMbps(link, twoWay.frameSize),
      )) ||
    (tests.includes('custom_stream') && configs.trafficGen.ratePct > 100) ||
    (tests.includes('udp_probe') &&
      isAbove(probeMbps(probe.frameSize, probe.intervalMs), carriedMbps(link, probe.frameSize)))
  );
}
