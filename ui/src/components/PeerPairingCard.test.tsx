import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import { ApiFailure } from '../lib/apiError';
import { type Device, fetchDevices, pairDevice } from '../lib/devices';
import { renderWithQueries } from '../pages/runHistoryHarness';
import { PeerPairingCard } from './PeerPairingCard';

vi.mock('../lib/devices', async (original) => ({
  ...(await original<object>()),
  fetchDevices: vi.fn(),
  pairDevice: vi.fn(),
}));

const oslo: Device = {
  id: 'b',
  name: 'Oslo',
  address: '192.0.2.10',
  port: 3842,
  createdAt: '2026-12-22T10:00:00Z',
  updatedAt: '2026-12-22T10:00:00Z',
};
const answer = (device: Device): void => {
  vi.mocked(fetchDevices).mockResolvedValue({ devices: [device], limit: 100 });
};

function show(peer: string, peerPort = 3842): void {
  renderWithQueries(
    <MemoryRouter>
      <AppContext.Provider value={{ peer, peerPort } as AppContextValue}>
        <PeerPairingCard />
      </AppContext.Provider>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  answer(oslo);
});

describe('PeerPairingCard', () => {
  it('pairs the device saved at the peer', async () => {
    show(' 192.0.2.10 ');
    await userEvent.click(await screen.findByTestId('peer-pairing-pair'));
    await userEvent.type(screen.getByTestId('pair-device-code'), 'THE-CODE');
    await userEvent.type(screen.getByTestId('pair-device-password'), 'secret');
    answer({ ...oslo, pairing: { fingerprint: 'AB:CD' } });
    await userEvent.click(screen.getByTestId('pair-device-confirm'));

    expect(pairDevice).toHaveBeenCalledExactlyOnceWith('b', 'THE-CODE', 'secret');
    expect(await screen.findByText('AB:CD')).toBeVisible();
    expect(screen.queryByTestId('peer-pairing-pair')).toBeNull();
  });

  it.each([
    ['192.0.2.11', 3842],
    ['192.0.2.10', 4000],
  ])('sends %s:%i, which is not saved, to the Devices page', async (peer, port) => {
    show(peer, port);
    expect(await screen.findByTestId('peer-pairing-not-saved')).toHaveTextContent(
      `No device is saved at ${peer}:${port}`,
    );
    expect(screen.getByTestId('peer-pairing-devices')).toHaveAttribute('href', '/devices');
    expect(screen.queryByTestId('peer-pairing-pair')).toBeNull();
  });

  it('asks for the peer first', async () => {
    show('');
    expect(await screen.findByTestId('peer-pairing-not-saved')).toHaveTextContent('Enter the');
    expect(screen.queryByTestId('peer-pairing-devices')).toBeNull();
  });

  it('says why the devices cannot be read', async () => {
    vi.mocked(fetchDevices).mockRejectedValue(
      new ApiFailure({ code: 'unavailable', message: 'Stem cannot read its device list.' }),
    );
    show('192.0.2.10');
    expect(await screen.findByTestId('peer-pairing-error')).toHaveTextContent('cannot read');
  });
});
