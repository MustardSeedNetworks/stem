import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import type { PacketPath, TestResult } from '../types/api';
import { TestResults } from './TestResults';

const xdp: PacketPath = {
  path: 'xdp',
  xdpAttach: 'native',
  zeroCopy: true,
  inKernelReflect: false,
  queues: 1,
  realtime: true,
  fallbackReason: null,
  detail: 'XDP native, zero-copy, 1 queue',
};
const fallback: PacketPath = {
  ...xdp,
  path: 'af_packet',
  xdpAttach: null,
  zeroCopy: false,
  fallbackReason: 'setup_failed',
  detail: 'XDP could not be set up (cannot allocate memory).',
};

function show(paths: (PacketPath | undefined)[], packetPathsDiffer?: boolean): void {
  const result: TestResult = {
    testType: 'udp_probe',
    module: 'measure',
    status: 'completed',
    verdict: 'pass',
    packetPathsDiffer,
    steps: paths.map((packetPath) => ({
      testType: 'udp_probe',
      module: 'measure',
      status: 'passed',
      result: { status: 'completed', verdict: 'pass', packetPath },
    })),
  };
  render(<TestResults testStatus="completed" result={result} />);
}

const lines = (): (string | null)[] =>
  screen.queryAllByTestId('test-packet-path').map((line) => line.textContent);

describe('the packet path of a test', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('en');
  });

  it('is on every test, with no note when all took the same', () => {
    show([xdp, xdp]);
    expect(lines()).toEqual([
      'Packet path in the test computer: XDP (native, zero-copy)',
      'Packet path in the test computer: XDP (native, zero-copy)',
    ]);
    expect(screen.queryByTestId('paths-differ')).toBeNull();
  });

  it('gives no reason for AF_PACKET when every test took it', () => {
    show([fallback, fallback]);
    expect(lines()).toEqual([
      'Packet path in the test computer: AF_PACKET',
      'Packet path in the test computer: AF_PACKET',
    ]);
  });

  it('says that the tests cannot be compared, and why one is not on XDP', () => {
    show([xdp, fallback], true);
    expect(lines()).toEqual([
      'Packet path in the test computer: XDP (native, zero-copy)',
      'Packet path in the test computer: AF_PACKET. XDP could not be set up, so Stem uses the slower AF_PACKET.',
    ]);
    expect(screen.getByTestId('paths-differ')).toHaveTextContent(
      "Don't compare their delays or their highest rates with each other.",
    );
  });

  it('says so in Spanish', async () => {
    await i18n.changeLanguage('es');
    show([xdp, fallback], true);
    expect(lines()[0]).toBe('Ruta de paquetes en el equipo de prueba: XDP (nativo, copia cero)');
    expect(screen.getByTestId('paths-differ')).toHaveTextContent(
      'No compare entre sí sus retardos ni sus tasas máximas.',
    );
  });

  it('says nothing for a run that recorded no path', () => {
    show([undefined, undefined]);
    expect(screen.getAllByTestId(/^run-plan-result-/)).toHaveLength(2);
    expect(lines()).toHaveLength(0);
    expect(screen.queryByTestId('paths-differ')).toBeNull();
  });

  it('is left out for a test whose path is not known', () => {
    show([undefined, xdp]);
    expect(lines()).toHaveLength(1);
  });
});
