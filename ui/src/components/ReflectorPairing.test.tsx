import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiFailure } from '../lib/apiError';
import {
  endPairing,
  forgetReflector,
  makePairingCode,
  pairWithReflector,
  readPairedReflector,
  readPairing,
} from '../lib/pairing';
import type { ReflectorPairing as Pairing } from '../types/generated/reflector-pairing';
import { PairedReflectorCard } from './PairedReflectorCard';
import { ReflectorPairing } from './ReflectorPairing';

vi.mock('../lib/pairing', () => ({
  readPairing: vi.fn(),
  makePairingCode: vi.fn(),
  endPairing: vi.fn(),
  readPairedReflector: vi.fn(),
  pairWithReflector: vi.fn(),
  forgetReflector: vi.fn(),
}));

const CODE = 'stem-pair-1.THE-CODE';
const FIREWALL = [
  { tool: 'firewalld', command: 'sudo firewall-cmd --permanent --add-port=3842/tcp' },
  { tool: 'ufw', command: 'sudo ufw allow 3842/tcp' },
];
const off: Pairing = { paired: false, port: 3842, firewall: FIREWALL };
const on: Pairing = { ...off, paired: true, fingerprint: 'AB:CD', since: '2026-12-22T10:00:00Z' };

const byId = (id: string) => screen.getByTestId(id);

async function makeACode(): Promise<void> {
  await waitFor(() => expect(byId('reflector-pairing-make')).toBeEnabled());
  await userEvent.click(byId('reflector-pairing-make'));
  const host = byId('make-pairing-code-host');
  await userEvent.clear(host);
  await userEvent.type(host, '192.0.2.10');
  await userEvent.type(byId('make-pairing-code-limit'), '50');
  await userEvent.type(byId('make-pairing-code-password'), 'my password');
  await userEvent.click(byId('make-pairing-code-confirm'));
}

beforeEach(() => {
  vi.mocked(readPairing).mockResolvedValue(off);
  vi.mocked(readPairedReflector).mockResolvedValue({ paired: false });
});

afterEach(() => {
  vi.clearAllMocks();
});

describe('ReflectorPairing', () => {
  it('shows a new code until it is copied, and how to open the firewall', async () => {
    vi.mocked(makePairingCode).mockResolvedValue({ code: CODE, pairing: { ...on, maxMbps: 50 } });
    render(<ReflectorPairing supported={true} />);

    await makeACode();

    expect(makePairingCode).toHaveBeenCalledWith('192.0.2.10', 50, 'my password');
    expect(await screen.findByTestId('reflector-pairing-code')).toHaveTextContent(CODE);
    expect(byId('reflector-pairing-firewall')).toHaveTextContent('sudo ufw allow 3842/tcp');

    expect(byId('reflector-pairing')).toHaveTextContent('50 Mbps');

    await userEvent.click(byId('reflector-pairing-copied'));
    expect(screen.queryByText(CODE)).not.toBeInTheDocument();
  });

  it('says what replacing a code ends before it does it', async () => {
    vi.mocked(readPairing).mockResolvedValue(on);
    render(<ReflectorPairing supported={true} />);
    await waitFor(() => expect(byId('reflector-pairing-make')).toHaveTextContent(/Replace/));

    await userEvent.click(byId('reflector-pairing-make'));

    expect(byId('make-pairing-code-dialog')).toHaveTextContent(/stops working at once/);
    expect(makePairingCode).not.toHaveBeenCalled();
  });

  it('keeps the address and asks for the password again after a wrong one', async () => {
    vi.mocked(makePairingCode).mockRejectedValue(
      new ApiFailure({ code: 'permission_denied', message: 'That password is not correct.' }),
    );
    render(<ReflectorPairing supported={true} />);

    await makeACode();

    expect(await screen.findByTestId('make-pairing-code-error')).toHaveTextContent(
      'That password is not correct.',
    );
    expect(byId('make-pairing-code-host')).toHaveValue('192.0.2.10');
    expect(byId('make-pairing-code-password')).toHaveValue('');
  });

  it('warns of a second reflector with the same code, until the code is replaced', async () => {
    vi.mocked(readPairing).mockResolvedValue({ ...on, restored: true });
    vi.mocked(makePairingCode).mockResolvedValue({ code: CODE, pairing: on });
    render(<ReflectorPairing supported={true} />);
    expect(await screen.findByTestId('reflector-pairing-restored')).toHaveTextContent(
      /came from a backup/,
    );

    await makeACode();

    await waitFor(() => expect(screen.queryByTestId('reflector-pairing-restored')).toBeNull());
  });

  it('names the test master using the reflector, and turns pairing off', async () => {
    const session = {
      peer: '192.0.2.20',
      test: 'broadcast',
      startedAt: '2026-12-22T10:00:00Z',
      endsAt: '2026-12-22T10:01:00Z',
    };
    vi.mocked(readPairing).mockResolvedValue({ ...on, session });
    vi.mocked(endPairing).mockResolvedValue(off);
    render(<ReflectorPairing supported={true} />);
    expect(await screen.findByTestId('reflector-pairing-session')).toHaveTextContent('192.0.2.20');

    await userEvent.click(byId('reflector-pairing-off'));

    await waitFor(() => expect(screen.queryByTestId('reflector-pairing-off')).toBeNull());
  });

  it('is absent where this build has no reflector', () => {
    render(<ReflectorPairing supported={false} />);
    expect(screen.queryByTestId('reflector-pairing')).toBeNull();
  });
});

describe('PairedReflectorCard', () => {
  it('takes a code without showing it, then forgets the reflector', async () => {
    vi.mocked(pairWithReflector).mockResolvedValue({
      paired: true,
      address: '192.0.2.10:3842',
      fingerprint: 'AB:CD',
    });
    vi.mocked(forgetReflector).mockResolvedValue({ paired: false });
    render(<PairedReflectorCard />);
    const field = await screen.findByTestId('paired-reflector-code');
    expect(field).toHaveAttribute('type', 'password');

    await userEvent.type(field, `  ${CODE} `);
    expect(byId('paired-reflector-pair')).toBeDisabled(); // until the password is there
    await userEvent.type(byId('paired-reflector-password'), 'secret');
    await userEvent.click(byId('paired-reflector-pair'));

    expect(pairWithReflector).toHaveBeenCalledWith(CODE, 'secret');
    expect(await screen.findByTestId('paired-reflector-address')).toHaveTextContent(
      '192.0.2.10:3842',
    );
    expect(byId('paired-reflector')).toHaveTextContent(/does not stop the code from working/);

    await userEvent.click(byId('paired-reflector-forget'));
    expect(await screen.findByTestId('paired-reflector-code')).toHaveValue('');
  });

  it('says why a code is refused', async () => {
    vi.mocked(pairWithReflector).mockRejectedValue(
      new ApiFailure({ code: 'invalid_input', message: 'The pairing code is incomplete.' }),
    );
    render(<PairedReflectorCard />);
    await userEvent.type(await screen.findByTestId('paired-reflector-code'), 'stem-pair-1.x');
    await userEvent.type(byId('paired-reflector-password'), 'secret');
    await userEvent.click(byId('paired-reflector-pair'));
    expect(await screen.findByTestId('paired-reflector-error')).toHaveTextContent('incomplete');
    // The code stays, to be corrected; the password does not.
    expect(byId('paired-reflector-code')).toHaveValue('stem-pair-1.x');
    expect(byId('paired-reflector-password')).toHaveValue('');
  });
});
