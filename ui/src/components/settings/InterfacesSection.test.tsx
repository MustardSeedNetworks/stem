/**
 * InterfacesSection.test.tsx — Settings lists every host interface with its
 * approval, and an administrator approves one there with the password; the
 * list is re-read so the row flips without a reload.
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AppContextValue } from '../../contexts/AppContext';
import { approveInterface } from '../../lib/interfaceApproval';
import { type InterfaceInfo, initialStats, type PacketPath } from '../../types/api';
import { InterfacesSection } from './InterfacesSection';

const { appContext } = vi.hoisted(() => ({
  appContext: { current: null as unknown as AppContextValue },
}));

vi.mock('../../contexts/AppContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../contexts/AppContext')>()),
  useAppContext: () => appContext.current,
}));

vi.mock('../../lib/interfaceApproval', () => ({
  approveInterface: vi.fn(),
}));

function iface(name: string, approved: boolean): InterfaceInfo {
  return { name, speed: 1000, approved } as InterfaceInfo;
}

let onRefresh: ReturnType<typeof vi.fn>;

function renderSection(
  interfaces: InterfaceInfo[],
  reflector: { on: string; path: PacketPath } | null = null,
): void {
  onRefresh = vi.fn();
  appContext.current = {
    interfaces,
    onRefresh,
    selectedInterface: reflector?.on ?? '',
    stats: { ...initialStats, reflectorPacketPath: reflector?.path },
  } as unknown as AppContextValue;
  render(<InterfacesSection />);
}

beforeEach(() => {
  vi.mocked(approveInterface).mockReset();
});

describe('InterfacesSection', () => {
  it('marks each interface approved or not, offering Approve only where needed', () => {
    renderSection([iface('eth0', false), iface('eth1', true)]);

    expect(screen.getByTestId('settings-interface-eth0')).toHaveTextContent('Needs approval');
    expect(screen.getByTestId('settings-interface-eth1')).toHaveTextContent('Approved');
    expect(screen.getByTestId('settings-interface-approve-eth0')).toBeInTheDocument();
    expect(screen.queryByTestId('settings-interface-approve-eth1')).toBeNull();
  });

  it('approves an interface with the password and re-reads the list', async () => {
    vi.mocked(approveInterface).mockResolvedValue();
    renderSection([iface('eth0', false)]);

    await userEvent.click(screen.getByTestId('settings-interface-approve-eth0'));
    await userEvent.type(screen.getByTestId('approve-interface-password'), 'hunter2-admin');
    await userEvent.click(screen.getByTestId('approve-interface-confirm'));

    expect(approveInterface).toHaveBeenCalledWith('eth0', 'hunter2-admin');
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it('keeps the dialog open on a refused password and re-reads nothing', async () => {
    vi.mocked(approveInterface).mockRejectedValue(new Error('wrong password'));
    renderSection([iface('eth0', false)]);

    await userEvent.click(screen.getByTestId('settings-interface-approve-eth0'));
    await userEvent.type(screen.getByTestId('approve-interface-password'), 'nope');
    await userEvent.click(screen.getByTestId('approve-interface-confirm'));

    expect(await screen.findByTestId('approve-interface-error')).toBeInTheDocument();
    expect(onRefresh).not.toHaveBeenCalled();
  });

  it('says so when the host reports no interfaces', () => {
    renderSection([]);

    expect(screen.getByTestId('settings-interfaces')).toHaveTextContent('no network interfaces');
  });

  it("shows the running reflector's packet path under its interface only", () => {
    renderSection([iface('eth0', true), iface('eth1', true)], {
      on: 'eth1',
      path: {
        path: 'af_packet',
        xdpAttach: null,
        zeroCopy: false,
        inKernelReflect: false,
        queues: 1,
        realtime: true,
        fallbackReason: 'unprivileged_container',
        detail: '',
      },
    });

    const row = screen.getByTestId('settings-interface-eth1');
    expect(row).toHaveTextContent('AF_PACKET');
    expect(row).toHaveTextContent('unprivileged container');
    expect(screen.getByTestId('settings-interface-eth0')).not.toHaveTextContent('AF_PACKET');
  });
});
