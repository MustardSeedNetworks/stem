import type { Meta, StoryObj } from '@storybook/react-vite';
import { useAuthStore } from '../../stores/auth-store';
import type { ReflectorPairing as Pairing } from '../../types/generated/reflector-pairing';
import { ReflectorPairing } from '../ReflectorPairing';

const FINGERPRINT = Array.from({ length: 32 }, (_, i) =>
  (i * 7 + 16).toString(16).toUpperCase(),
).join(':');

const off: Pairing = {
  paired: false,
  port: 3842,
  twoWayPort: 3843,
  firewall: [
    {
      tool: 'firewalld',
      command:
        'sudo firewall-cmd --permanent --add-port=3842/tcp --add-port=3843/udp && sudo firewall-cmd --reload',
    },
    { tool: 'ufw', command: 'sudo ufw allow 3842/tcp && sudo ufw allow 3843/udp' },
  ],
};
const inUse: Pairing = {
  ...off,
  paired: true,
  fingerprint: FINGERPRINT,
  since: '2026-12-22T10:00:00Z',
  maxMbps: 1000,
  session: {
    peer: '192.0.2.20',
    test: 'broadcast',
    startedAt: '2026-12-22T10:00:00Z',
    endsAt: '2026-12-22T10:20:00Z',
  },
};

/** The daemon's answer to every request the card makes, for as long as it is shown. */
function daemonAnswers(body: Pairing) {
  return (): (() => void) => {
    const real = window.fetch;
    useAuthStore.setState({ isAuthenticated: true });
    window.fetch = () => Promise.resolve(Response.json(body));
    return () => {
      useAuthStore.setState({ isAuthenticated: false });
      window.fetch = real;
    };
  };
}

const meta: Meta<typeof ReflectorPairing> = {
  title: 'Components/ReflectorPairing',
  component: ReflectorPairing,
  args: { supported: true },
};

export default meta;
type Story = StoryObj<typeof ReflectorPairing>;

export const NotPaired: Story = { beforeEach: daemonAnswers(off) };

export const InUse: Story = { beforeEach: daemonAnswers(inUse) };

export const NeedsARestart: Story = {
  beforeEach: daemonAnswers({ ...inUse, session: undefined, twoWay: 'restart' }),
};
