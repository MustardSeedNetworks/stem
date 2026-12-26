/**
 * PacketPathLine.test.tsx — the packet path and its fallback reason, as
 * rendered from the real locale catalogs (ADR-0014 §4).
 */
import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import type { PacketPath } from '../types/api';
import { PacketPathLine } from './PacketPathLine';

type Reason = NonNullable<PacketPath['fallbackReason']>;

const reasons: Record<Reason, string> = {
  unprivileged_container: 'unprivileged container',
  missing_capability: 'missing CAP_BPF',
  kernel_too_old: 'older than 5.9',
  driver_rejected: 'driver refused XDP',
  setup_failed: 'could not be set up',
  interface_busy: 'already uses XDP',
  memlock_limit: 'memory-lock limit',
  not_built: 'no XDP packet path',
  jumbo_mtu: 'keep jumbo frames',
  vlan_stripping: 'keep the tags',
  vlan_file_unreadable: 'vlan-stripping.json',
  library_missing: 'libxdp is not installed',
};

function fallback(reason: Reason): PacketPath {
  return {
    path: reason === 'not_built' ? 'none' : 'af_packet',
    xdpAttach: null,
    zeroCopy: false,
    inKernelReflect: false,
    queues: 1,
    realtime: true,
    fallbackReason: reason,
    detail: `server detail for ${reason}`,
  };
}

const xdp: PacketPath = {
  path: 'xdp',
  xdpAttach: 'native',
  zeroCopy: true,
  inKernelReflect: false,
  queues: 4,
  realtime: true,
  fallbackReason: null,
  detail: 'XDP, native attach, zero-copy, 4 receive queues.',
};

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('PacketPathLine', () => {
  it('says why a reflector that runs may answer nothing', () => {
    const { rerender } = render(<PacketPathLine path={xdp} />);
    expect(screen.queryByTestId('packet-path-not-promiscuous')).toBeNull();
    expect(screen.queryByTestId('packet-path-other-address')).toBeNull();

    rerender(
      <PacketPathLine path={{ ...xdp, notPromiscuous: true, otherAddress: '02:00:00:00:00:07' }} />,
    );
    expect(screen.getByTestId('packet-path-not-promiscuous')).toHaveTextContent('promiscuous');
    expect(screen.getByTestId('packet-path-other-address')).toHaveTextContent('02:00:00:00:00:07');
  });

  it('names XDP with its attach mode and bind mode, and no reason', () => {
    render(<PacketPathLine path={xdp} />);

    expect(screen.getByTestId('packet-path')).toHaveTextContent('XDP (native, zero-copy)');
    expect(screen.queryByTestId('packet-path-reason')).toBeNull();
    expect(screen.queryByTestId('packet-path-normal-priority')).toBeNull();
  });

  it('says when the kernel answers the frames itself', () => {
    render(
      <PacketPathLine
        path={{
          ...xdp,
          zeroCopy: false,
          inKernelReflect: true,
          detail: 'XDP, native attach, answered in the kernel, 4 receive queues.',
        }}
      />,
    );

    expect(screen.getByTestId('packet-path')).toHaveTextContent(
      'XDP (native, answered in the kernel)',
    );
    expect(screen.queryByTestId('packet-path-normal-priority')).toBeNull();
  });

  it.each(Object.entries(reasons) as [Reason, string][])(
    'explains the %s fallback',
    (reason, text) => {
      render(<PacketPathLine path={fallback(reason)} />);

      const line = screen.getByTestId('packet-path-reason');
      expect(line).toHaveAttribute('data-reason', reason);
      expect(line).toHaveTextContent(text);
      expect(line).toHaveAttribute('title', `server detail for ${reason}`);
    },
  );

  it('says when replies run at normal priority', () => {
    render(<PacketPathLine path={{ ...xdp, realtime: false }} />);

    expect(screen.getByTestId('packet-path-normal-priority')).toHaveTextContent('normal priority');
  });

  it('renders every reason in Spanish', async () => {
    await i18n.changeLanguage('es');
    for (const reason of Object.keys(reasons) as Reason[]) {
      const { unmount } = render(<PacketPathLine path={fallback(reason)} />);
      const text = screen.getByTestId('packet-path-reason').textContent ?? '';
      expect(text).not.toContain('reflector.packetPath');
      expect(text).not.toBe(
        i18n.getFixedT('en', 'common')(`reflector.packetPath.reason.${reason}`),
      );
      unmount();
    }
  });
});
