/**
 * ReflectorPage tests.
 *
 * The page's job is to tell an operator, at a glance, whether the reflector
 * can run here and whether it is running. Two states are easy to get wrong and
 * expensive when wrong: a platform that has no reflector dataplane at all
 * (macOS / Windows builds), where zeroed counters would read as "running fine
 * with no traffic"; and a run that ended in error, which must not read as idle.
 * These assert what the operator sees, not which helpers were called.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AppContextValue } from '../contexts/AppContext';
import type { RoleContextValue, StemRole } from '../contexts/RoleContext';
import type { Capabilities } from '../hooks/useCapabilities';
import type { ApiError } from '../lib/apiError';
import { approveInterface } from '../lib/interfaceApproval';
import type { StopOutcome } from '../stores/test-store';
import type { InterfaceInfo, Stats } from '../types/api';
import { ReflectorPage } from './ReflectorPage';

const { appContext, roleContext, capabilities } = vi.hoisted(() => ({
  appContext: { current: null as unknown as AppContextValue },
  roleContext: { current: null as unknown as RoleContextValue },
  capabilities: { current: null as unknown as Capabilities },
}));

vi.mock('../contexts/AppContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../contexts/AppContext')>()),
  useAppContext: () => appContext.current,
}));

vi.mock('../contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../contexts/RoleContext')>()),
  useRole: () => roleContext.current,
}));

vi.mock('../hooks/useCapabilities', () => ({
  useCapabilities: () => capabilities.current,
}));

// These cards fetch on their own and have their own tests.
vi.mock('../components/HostReadinessCard', () => ({
  HostReadinessCard: () => null,
}));

vi.mock('../components/ReflectorPairing', () => ({
  ReflectorPairing: (): null => null,
}));

vi.mock('../components/ReflectorAutostart', () => ({
  ReflectorAutostart: () => null,
}));

vi.mock('../lib/interfaceApproval', () => ({
  approveInterface: vi.fn(),
}));

const eth0: InterfaceInfo = {
  name: 'eth0',
  mac: '00:11:22:33:44:55',
  speed: 10000,
  duplex: 'full',
  driver: 'ixgbe',
  state: 'up',
  xdp: true,
  score: 92,
} as InterfaceInfo;

function makeStats(overrides: Partial<Stats> = {}): Stats {
  return {
    packetsReceived: 0,
    packetsSent: 0,
    bytesReceived: 0,
    bytesSent: 0,
    currentPps: 0,
    currentMbps: 0,
    uptime: 0,
    testStatus: 'idle',
    ...overrides,
  } as Stats;
}

interface Options {
  stats?: Partial<Stats>;
  role?: StemRole;
  reflectorSupported?: boolean;
  reason?: string;
  selectedInterface?: string;
  reflectorStartError?: ApiError | null;
  isStartingReflector?: boolean;
  reflectorStopOutcome?: StopOutcome;
}

function renderPage(options: Options = {}) {
  const setRole = vi.fn();
  const onStartReflector = vi.fn();
  const onStopReflector = vi.fn();
  const setSelectedInterface = vi.fn();
  const onRefresh = vi.fn();

  capabilities.current = {
    reflector:
      options.reflectorSupported === false
        ? { supported: false, reason: options.reason }
        : { supported: true },
    testMaster: { supported: true },
  };

  roleContext.current = {
    role: options.role ?? 'reflector',
    setRole,
    isSwitchingRole: false,
    roleSwitchError: null,
    clearRoleSwitchError: vi.fn(),
  };

  appContext.current = {
    interfaces: [eth0],
    selectedInterface: options.selectedInterface ?? 'eth0',
    setSelectedInterface,
    onRefresh,
    stats: makeStats(options.stats),
    reflectorProfile: 'netally',
    setReflectorProfile: vi.fn(),
    onStartReflector,
    onStopReflector,
    isStartingReflector: options.isStartingReflector ?? false,
    reflectorStopOutcome: options.reflectorStopOutcome ?? { kind: 'idle' },
    reflectorStartError: options.reflectorStartError ?? null,
  } as unknown as AppContextValue;

  const { rerender } = render(<ReflectorPage />);
  return { setRole, onStartReflector, onStopReflector, setSelectedInterface, onRefresh, rerender };
}

describe('ReflectorPage — platform support', () => {
  afterEach(cleanup);

  it('reports counters as unavailable rather than as zeroes on an unsupported platform', () => {
    renderPage({ reflectorSupported: false, reason: 'CGO + Linux required' });

    expect(
      screen.getByText('Reflector counters are not available on this platform'),
    ).toBeInTheDocument();
    // The reason appears twice by design — in the rollup body and again in
    // the banner. Scope to the banner so this asserts one place, not both.
    expect(screen.getByTestId('reflector-platform-banner')).toHaveTextContent(
      'CGO + Linux required',
    );
    expect(screen.queryByText('Reflector is idle')).toBeNull();
  });

  it('disables Start and says why when the dataplane is missing', () => {
    renderPage({ reflectorSupported: false, reason: 'CGO + Linux required' });

    const start = screen.getByTestId('reflector-start-button');
    expect(start).toHaveAttribute('aria-disabled', 'true');
    expect(start).toHaveAccessibleDescription(/Linux/i);
    fireEvent.click(start);
    expect(start).toHaveAttribute('aria-disabled', 'true');
  });

  it('offers the Test Master switch from the platform banner', async () => {
    const { setRole } = renderPage({ reflectorSupported: false, reason: 'no dataplane' });

    await userEvent.click(screen.getByRole('button', { name: /test master/i }));

    expect(setRole).toHaveBeenCalledWith('test_master');
  });

  it('names the platform limit in the banner and in the Start tooltip, which Escape dismisses', () => {
    renderPage({ reflectorSupported: false, reason: 'CGO + Linux required' });

    expect(screen.getByTestId('reflector-platform-banner')).toHaveTextContent(
      'Reflector mode is not available on this platform.',
    );
    const start = screen.getByTestId('reflector-start-button');
    const tooltip = screen.getByRole('tooltip', { hidden: true });
    expect(tooltip).toHaveTextContent('Reflector mode is not available on this platform.');
    fireEvent.focus(start);
    expect(tooltip.className).not.toContain('invisible');
    fireEvent.keyDown(start, { key: 'Escape' });
    expect(tooltip.className).toContain('invisible');
  });

  it('shows no platform banner when the reflector is supported', () => {
    renderPage();

    expect(screen.queryByTestId('reflector-platform-banner')).toBeNull();
    const start = screen.getByTestId('reflector-start-button');
    expect(start).toBeEnabled();
    expect(start).not.toHaveAccessibleDescription(/not available on this platform/i);
    expect(screen.queryByRole('tooltip', { hidden: true })).toBeNull();
  });
});

describe('ReflectorPage — run state', () => {
  afterEach(cleanup);

  it('surfaces the reflector error message instead of showing the page as idle', () => {
    // One of the five sentences internal/api/run_error.go classifies a failure
    // into, verbatim: the fixture used to invent wording the daemon never sent,
    // because /api/v1/stats carried no errorMessage at all before #1251.
    const cause = 'The interface or port is already in use by another process.';
    renderPage({ stats: { testStatus: 'error', errorMessage: cause } });

    expect(screen.getByText(cause)).toBeInTheDocument();
    expect(screen.queryByText('Reflector is idle')).toBeNull();
  });

  it('shows the next step under the failed run headline', () => {
    renderPage({
      stats: {
        testStatus: 'error',
        errorMessage: 'The interface is not approved for packet capture.',
        errorHint: 'Run `sudo stem attachment-policy add eth0`.',
      },
    });

    expect(screen.getByText(/attachment-policy add eth0/)).toBeInTheDocument();
  });

  it('falls back to a generic headline when an errored run recorded no message', () => {
    renderPage({ stats: { testStatus: 'error' } });

    expect(screen.getByText('The reflector stopped with an error')).toBeInTheDocument();
  });

  it('names the interface it is reflecting on while running', () => {
    renderPage({ stats: { testStatus: 'running' }, selectedInterface: 'eth0' });

    expect(screen.getByText('Reflecting on eth0')).toBeInTheDocument();
  });

  it('carries the rollup and counters through a run as the stats arrive', () => {
    const { rerender } = renderPage();
    const rollup = screen.getByTestId('status-rollup');
    expect(rollup).toHaveAttribute('data-state', 'idle');
    expect(rollup).toHaveTextContent('Idle');

    const live = (stats: Partial<Stats>): void => {
      appContext.current = { ...appContext.current, stats: makeStats(stats) };
      rerender(<ReflectorPage />);
    };

    live({ testStatus: 'running', packetsReceived: 1200, packetsSent: 1100, currentPps: 400 });
    expect(rollup).toHaveAttribute('data-state', 'ok');
    expect(rollup).toHaveTextContent('All clear');
    expect(screen.getByTestId('stats-packets-received')).toHaveTextContent('1.20K');

    live({ testStatus: 'cancelled', packetsReceived: 1200 });
    expect(rollup).toHaveAttribute('data-state', 'warn');
    expect(rollup).toHaveTextContent('Degraded');

    live({ testStatus: 'error', packetsReceived: 1200 });
    expect(rollup).toHaveAttribute('data-state', 'crit');
    expect(rollup).toHaveTextContent('Critical');
  });

  it('distinguishes a cancelled run from an idle one', () => {
    renderPage({ stats: { testStatus: 'cancelled' } });

    expect(screen.getByText('The last reflector run was cancelled')).toBeInTheDocument();
  });

  it('offers Stop, not Start, while the reflector is running', async () => {
    const { onStopReflector } = renderPage({ stats: { testStatus: 'running' } });

    expect(screen.queryByTestId('reflector-start-button')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /stop/i }));

    expect(onStopReflector).toHaveBeenCalledTimes(1);
  });

  it('keeps Start disabled until an interface is chosen', () => {
    renderPage({ selectedInterface: '' });

    expect(screen.getByTestId('reflector-start-button')).toBeDisabled();
  });

  it('announces a failed start to assistive technology', () => {
    renderPage({
      reflectorStartError: {
        code: 'permission_denied',
        message: 'permission denied opening eth0',
        hint: 'Grant Stem raw socket access.',
        requestId: 'req-refl-1',
      },
    });

    const alert = screen.getByTestId('action-error');
    expect(alert).toHaveAttribute('role', 'alert');
    expect(alert).toHaveTextContent('permission denied opening eth0');
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('raw socket');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-refl-1');
    expect(screen.queryByTestId('start-error-approve')).toBeNull();
  });

  it('offers approval in place when the interface is not approved, not a host command', async () => {
    vi.mocked(approveInterface).mockResolvedValue();
    const { setSelectedInterface, onRefresh, onStartReflector } = renderPage({
      reflectorStartError: {
        code: 'interface_not_approved',
        message:
          'Interface eth0 needs administrator approval before Stem sends test traffic on it.',
        hint: 'Run `sudo stem interface approve eth0` on this host.',
        requestId: 'req-refl-2',
      },
    });

    const hint = screen.getByTestId('action-error-hint');
    expect(hint).not.toHaveTextContent('sudo');
    expect(hint).toHaveTextContent('password');

    await userEvent.click(screen.getByTestId('start-error-approve'));
    expect(screen.getByTestId('approve-interface-dialog')).toBeInTheDocument();
    await userEvent.type(screen.getByTestId('approve-interface-password'), 'hunter2-admin');
    await userEvent.click(screen.getByTestId('approve-interface-confirm'));

    expect(approveInterface).toHaveBeenCalledWith('eth0', 'hunter2-admin');
    expect(setSelectedInterface).toHaveBeenCalledWith('eth0');
    expect(onRefresh).toHaveBeenCalledTimes(1);
    expect(onStartReflector).not.toHaveBeenCalled();
  });
});

describe('ReflectorPage — counters', () => {
  afterEach(cleanup);

  it.each([
    [999, '999'],
    [1500, '1.50K'],
    [2_500_000, '2.50M'],
    [3_200_000_000, '3.20B'],
  ])('abbreviates %d packets as %s', (received, expected) => {
    renderPage({ stats: { packetsReceived: received } });

    expect(screen.getByTestId('stats-packets-received')).toHaveTextContent(expected);
  });

  it('shows every counter and offers the interface picker', () => {
    renderPage({ stats: { packetsSent: 2_500_000, currentPps: 1500, currentMbps: 12.5 } });

    expect(screen.getByTestId('stats-packets-received')).toBeInTheDocument();
    expect(screen.getByTestId('stats-packets-sent')).toHaveTextContent('2.50M');
    expect(screen.getByTestId('stats-current-rate')).toHaveTextContent('1.50K');
    expect(screen.getByTestId('stats-current-rate')).toHaveTextContent('12.50');
    expect(screen.getByTestId('stats-uptime')).toBeInTheDocument();
    expect(screen.getByRole('combobox')).toHaveValue('eth0');
  });

  it('renders uptime zero-padded so the column does not jitter', () => {
    renderPage({ stats: { uptime: 3661 } });

    expect(screen.getByTestId('stats-uptime')).toHaveTextContent('01:01:01');
  });

  it('shows the selected interface details', () => {
    renderPage();

    expect(screen.getByText('00:11:22:33:44:55')).toBeInTheDocument();
    expect(screen.getByText('ixgbe')).toBeInTheDocument();
    expect(screen.getByText('92')).toBeInTheDocument();
  });

  it('omits the interface card when the selection matches no known interface', () => {
    renderPage({ selectedInterface: 'eth9' });

    expect(screen.queryByText('00:11:22:33:44:55')).toBeNull();
  });
});

describe('ReflectorPage — role and platform banners together', () => {
  afterEach(cleanup);

  it('leaves only the platform banner when the dataplane is missing on a Test Master', () => {
    renderPage({ reflectorSupported: false, reason: 'CGO + Linux required', role: 'test_master' });

    expect(screen.getByTestId('reflector-platform-banner')).toBeInTheDocument();
    expect(screen.queryByTestId('role-guard-banner')).toBeNull();
  });

  it('drops the switch action the operator has already taken', () => {
    renderPage({ reflectorSupported: false, role: 'test_master' });

    expect(screen.queryByRole('button', { name: /switch to test master/i })).toBeNull();
  });

  it('still asks a Test Master to switch roles where the reflector can run', () => {
    renderPage({ role: 'test_master' });

    expect(screen.getByTestId('role-guard-banner')).toBeInTheDocument();
    expect(screen.queryByTestId('reflector-platform-banner')).toBeNull();
  });
});
