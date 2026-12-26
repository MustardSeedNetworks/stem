/**
 * TestRunControls.i18n.test.tsx — the run controls render real locale copy.
 *
 * Inherits TopBar.i18n.test.tsx's reason, and its assertions, from before the
 * controls moved out of the retired top bar (UI-STEM-9): the rest of the suite
 * renders components without initialising i18n, so a `t()` that resolves to
 * nothing still "passes" — the raw key is a non-empty string and testid
 * assertions never look at it (#654). These import the real i18n instance, the
 * same `internal/i18n/locales` JSON the browser loads, and assert the visible
 * strings in both locales.
 */
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import i18n from '../i18n';
import { useFormSettingsStore } from '../stores/form-settings-store';
import type { StopOutcome } from '../stores/test-store';
import { initialStats } from '../types/api';
import { defaultPathCheckConfig } from './PathCheckConfigForm';
import { defaultProbeConfig } from './ProbeConfigForm';
import { defaultRFC2544Config } from './RFC2544ConfigForm';
import { defaultRFC6349Config } from './RFC6349ConfigForm';
import { TestRunControls } from './TestRunControls';
import { defaultTrafficGenConfig } from './TrafficGenConfigForm';
import { defaultTwoWayConfig } from './TwoWayConfigForm';
import { defaultY1564Config } from './Y1564ConfigForm';

const role = { current: 'test_master' };

vi.mock('../contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useRole: () => ({ role: role.current }),
}));

const context = {
  interfaces: [],
  selectedInterface: '',
  setSelectedInterface: (): void => undefined,
  peer: '',
  setPeer: (): void => undefined,
  peerPort: 3842,
  setPeerPort: (): void => undefined,
  stats: initialStats,
  isStartingTest: false,
  stopOutcome: { kind: 'idle' } as StopOutcome,
  testStartError: null,
  selectedTests: ['rfc2544_throughput'],
  rfc2544Config: defaultRFC2544Config,
  y1564Config: defaultY1564Config,
  pathCheckConfig: defaultPathCheckConfig,
  rfc6349Config: defaultRFC6349Config,
  trafficGenConfig: defaultTrafficGenConfig,
  probeConfig: defaultProbeConfig,
  twoWayConfig: defaultTwoWayConfig,
  onStartTest: (): void => undefined,
  onStopTest: (): void => undefined,
  testProgress: {
    status: 'idle' as const,
    currentTest: null,
    expectedDuration: 0,
    startedAt: null,
  },
} as unknown as AppContextValue;

const renderControls = (
  overrides: Partial<AppContextValue> = {},
  groups: Parameters<typeof TestRunControls>[0]['groups'] = ['rfc2544'],
): void => {
  render(
    <AppContext.Provider value={{ ...context, ...overrides }}>
      <TestRunControls groups={groups} />
    </AppContext.Provider>,
  );
};

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('TestRunControls — renders real locale copy', () => {
  it('labels every control in English', async () => {
    await i18n.changeLanguage('en');
    renderControls();

    expect(screen.getByLabelText('Select network interface')).toBeInTheDocument();
    expect(screen.getByLabelText('Reflector host or IP')).toBeInTheDocument();
    expect(screen.getByLabelText('Reflector UDP port')).toBeInTheDocument();
    expect(screen.getByTestId('start-test-button')).toBeInTheDocument();
  });

  it('labels every control in Spanish, with no English left behind', async () => {
    await i18n.changeLanguage('es');
    renderControls();

    expect(screen.queryByLabelText('Select network interface')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Seleccionar interfaz de red')).toBeInTheDocument();
    expect(screen.getByLabelText('Host o IP del Reflector')).toBeInTheDocument();
    expect(screen.getByLabelText('Puerto UDP del Reflector')).toBeInTheDocument();
  });

  it('interpolates the test name instead of concatenating it', async () => {
    await i18n.changeLanguage('es');
    renderControls({
      stats: { ...initialStats, testStatus: 'running', currentTest: 'RFC 2544' },
    });

    // Interpolated, not "Ejecutando" + ": " + name glued together in JSX —
    // word order round the value is the locale's to decide.
    expect(screen.getByText('Ejecutando: RFC 2544')).toBeInTheDocument();
  });

  it('renders nothing for a Reflector-role stem', async () => {
    await i18n.changeLanguage('en');
    role.current = 'reflector';
    renderControls();

    // RoleGuard on the page already says the role is wrong; a disabled run row
    // underneath would say it a second time.
    expect(screen.queryByTestId('test-run-controls')).not.toBeInTheDocument();
    role.current = 'test_master';
  });
});

describe('TestRunControls — Start runs this page’s tests only', () => {
  const ready = { selectedInterface: 'eth0', peer: '10.0.0.2' };

  it('starts the ticked tests in its own groups and none from other pages', async () => {
    const onStartTest = vi.fn();
    renderControls(
      {
        ...ready,
        onStartTest,
        selectedTests: ['rfc2544_throughput', 'y1564_config', 'tsn_latency', 'rfc2889_forwarding'],
      },
      ['rfc2889', 'pathCheck', 'tsn'],
    );

    await userEvent.click(screen.getByTestId('start-test-button'));

    expect(onStartTest).toHaveBeenCalledWith(['tsn_latency', 'rfc2889_forwarding']);
  });

  it('blocks Start and says why when nothing of its own is ticked', () => {
    renderControls({ ...ready, selectedTests: ['rfc2544_throughput'] }, ['probe']);

    expect(screen.getByTestId('start-test-button')).toBeDisabled();
    expect(screen.getByTestId('run-none-selected')).toHaveTextContent(
      'Tick a test above to run it.',
    );
  });

  it('offers Start without a hint once one of its tests is ticked and the target is set', () => {
    renderControls({ ...ready, selectedTests: ['udp_probe'] }, ['probe']);

    expect(screen.getByTestId('start-test-button')).toBeEnabled();
    expect(screen.queryByTestId('run-none-selected')).toBeNull();
    expect(screen.queryByTestId('run-blocked-reason')).toBeNull();
  });

  it.each([
    [{ selectedInterface: '' }, 'Choose a network interface to run.'],
    [{ peer: '  ' }, "Enter the reflector's host or IP to run."],
    [{ peerPort: 0 }, 'Enter a reflector port from 1 to 65535 to run.'],
    [{ peerPort: 65536 }, 'Enter a reflector port from 1 to 65535 to run.'],
  ] as const)('blocks Start and names what is missing: %o', (missing, reason) => {
    renderControls({ ...ready, selectedTests: ['udp_probe'], ...missing }, ['probe']);

    expect(screen.getByTestId('start-test-button')).toBeDisabled();
    expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent(reason);
  });

  it('blocks Start while a form shows settings that a run would not use', () => {
    useFormSettingsStore.getState().setUsable('form', false);
    renderControls({ ...ready, selectedTests: ['udp_probe'] }, ['probe']);
    expect(screen.getByTestId('start-test-button')).toBeDisabled();
    expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent(
      'Correct the settings marked with an error to run.',
    );

    act(() => useFormSettingsStore.getState().setUsable('form', true));
    expect(screen.getByTestId('start-test-button')).toBeEnabled();
  });

  it('runs an IMIX alone on throughput but not on frame loss, which needs a fixed size', () => {
    const rfc2544Config = {
      ...defaultRFC2544Config,
      frameSizes: [],
      imix: [
        { size: 64, weight: 7 },
        { size: 1518, weight: 1 },
      ],
    };
    renderControls({ ...ready, rfc2544Config, selectedTests: ['rfc2544_throughput'] });
    expect(screen.getByTestId('start-test-button')).toBeEnabled();
    cleanup();

    renderControls({
      ...ready,
      rfc2544Config,
      selectedTests: ['rfc2544_throughput', 'rfc2544_frame_loss'],
    });
    expect(screen.getByTestId('start-test-button')).toBeDisabled();
    expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent(
      'Tick a frame size to run: only RFC 2544 throughput and latency and the Y.1564 tests can run on a mix alone.',
    );
  });

  it('says why Start is blocked in Spanish too', async () => {
    await i18n.changeLanguage('es');
    renderControls({ ...ready, peer: '', selectedTests: ['udp_probe'] }, ['probe']);

    expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent(
      'Introduzca el host o la IP del Reflector para ejecutar.',
    );
  });
});

describe('TestRunControls — the target and Stop', () => {
  it('hands the typed peer and port to the run', () => {
    const setPeer = vi.fn();
    const setPeerPort = vi.fn();
    renderControls({ setPeer, setPeerPort });

    fireEvent.change(screen.getByTestId('peer-input'), { target: { value: '192.0.2.7' } });
    fireEvent.change(screen.getByTestId('peer-port-input'), { target: { value: '4000' } });

    expect(setPeer).toHaveBeenCalledWith('192.0.2.7');
    // A number, as the start request sends it, not the field's text.
    expect(setPeerPort).toHaveBeenCalledWith(4000);
  });

  it('replaces Start with Stop while a test runs', async () => {
    const onStopTest = vi.fn();
    renderControls({ stats: { ...initialStats, testStatus: 'running' }, onStopTest });

    expect(screen.queryByTestId('start-test-button')).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId('stop-test-button'));

    expect(onStopTest).toHaveBeenCalledOnce();
  });

  it.each([
    ['starting', 'Starting: RFC 2544'],
    ['completed', 'Completed: RFC 2544'],
    ['error', 'Error: RFC 2544'],
    ['cancelled', 'Stopped: RFC 2544'],
  ] as const)('says how the run stands when it is %s', (testStatus, text) => {
    renderControls({ stats: { ...initialStats, testStatus, currentTest: 'RFC 2544' } });

    expect(screen.getByText(text)).toBeInTheDocument();
  });
});

describe('the link decides what may run', () => {
  const ready = { selectedInterface: 'eth0', peer: '192.0.2.2', selectedTests: ['y1564_config'] };
  const on = (linkSpeed?: { mbps: number; source: 'reported' | 'entered' }) =>
    [
      { name: 'eth0', approved: true, ...(linkSpeed ? { linkSpeed } : {}) },
    ] as unknown as AppContextValue['interfaces'];

  it('keeps Run off until the speed is known', () => {
    renderControls({ ...ready, interfaces: on() }, ['y1564']);
    expect(screen.getByTestId('start-test-button')).toBeDisabled();
    expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent('Enter the speed');
    expect(screen.getByTestId('link-speed-input')).toBeInTheDocument();
  });

  it.each([
    [104, false],
    [100, true],
  ])('a CIR of 100 Mbps with 1518-byte frames on %d Mbps', (mbps, blocked) => {
    const y1564Config = { ...defaultY1564Config, frameSizes: [1518] };
    renderControls({ ...ready, y1564Config, interfaces: on({ mbps, source: 'reported' }) }, [
      'y1564',
    ]);
    const run = screen.getByTestId('start-test-button');
    if (blocked) {
      expect(run).toBeDisabled();
      expect(screen.getByTestId('run-blocked-reason')).toHaveTextContent(
        'more than the link carries',
      );
    } else {
      expect(run).toBeEnabled();
    }
  });
});
