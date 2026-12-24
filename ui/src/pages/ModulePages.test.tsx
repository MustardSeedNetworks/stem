/**
 * Each module page is where its tests are picked and configured: the picker
 * and, once a test is ticked, its form. There is no other place to do it, so a
 * page that rendered only a title would leave the module unusable.
 */
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultPathCheckConfig } from '../components/PathCheckConfigForm';
import { defaultProbeConfig } from '../components/ProbeConfigForm';
import { defaultRFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultRFC2889Config } from '../components/RFC2889ConfigForm';
import { defaultTrafficGenConfig } from '../components/TrafficGenConfigForm';
import { defaultTSNConfig } from '../components/TSNConfigForm';
import { defaultY1564Config } from '../components/Y1564ConfigForm';
import type { AppContextValue } from '../contexts/AppContext';
import { LicenseProvider } from '../contexts/LicenseContext';
import type { RoleContextValue } from '../contexts/RoleContext';
import { BenchmarkPage } from './BenchmarkPage';
import { CertifyPage } from './CertifyPage';
import { MeasurePage } from './MeasurePage';
import { ServiceTestPage } from './ServiceTestPage';
import { TrafficGenPage } from './TrafficGenPage';

const { appContext, roleContext } = vi.hoisted(() => ({
  appContext: { current: null as unknown as AppContextValue },
  roleContext: { current: null as unknown as RoleContextValue },
}));

vi.mock('../contexts/AppContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../contexts/AppContext')>()),
  useAppContext: () => appContext.current,
}));

// The licence fetch never settles: the "status unknown" branch renders the
// module as-is, which is what these assert.
vi.mock('../stores/auth-store', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../stores/auth-store')>()),
  authFetch: () => new Promise<Response>(() => undefined),
}));

vi.mock('../contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../contexts/RoleContext')>()),
  useRole: () => roleContext.current,
}));

function setContext(selectedTests: string[], toggleTest = vi.fn()): void {
  appContext.current = {
    rfc2544Config: defaultRFC2544Config,
    setRFC2544Config: () => {},
    rfc2889Config: defaultRFC2889Config,
    setRFC2889Config: () => {},
    pathCheckConfig: defaultPathCheckConfig,
    setPathCheckConfig: () => {},
    y1564Config: defaultY1564Config,
    setY1564Config: () => {},
    probeConfig: defaultProbeConfig,
    setProbeConfig: () => {},
    tsnConfig: defaultTSNConfig,
    setTSNConfig: () => {},
    trafficGenConfig: defaultTrafficGenConfig,
    setTrafficGenConfig: () => {},
    selectedTests,
    toggleTest,
  } as unknown as AppContextValue;
  roleContext.current = { role: 'test_master', setRole: () => {} } as unknown as RoleContextValue;
}

function renderPage(Page: () => React.ReactElement): void {
  render(
    <LicenseProvider>
      <Page />
    </LicenseProvider>,
  );
}

afterEach(cleanup);

const pages = [
  {
    name: 'Benchmark',
    Page: BenchmarkPage,
    pickers: ['rfc2544'],
    selected: 'rfc2544_throughput',
    form: 'rfc2544-config-form',
  },
  {
    name: 'ServiceTest',
    Page: ServiceTestPage,
    pickers: ['y1564', 'mef'],
    selected: 'y1564_config',
    form: 'y1564-config-form',
  },
  {
    name: 'TrafficGen',
    Page: TrafficGenPage,
    pickers: ['trafficgen'],
    selected: 'custom_stream',
    form: 'trafficgen-config-form',
  },
  {
    name: 'Measure',
    Page: MeasurePage,
    pickers: ['probe'],
    selected: 'udp_probe',
    form: 'probe-config-form',
  },
  {
    name: 'Certify',
    Page: CertifyPage,
    pickers: ['rfc2889', 'pathCheck', 'tsn'],
    selected: 'rfc2889_forwarding',
    form: 'rfc2889-config-form',
  },
] as const;

describe.each(pages)('$name page', ({ Page, pickers, selected, form }) => {
  it('offers its own test pickers with nothing of its own selected', () => {
    setContext(['reflect']);
    renderPage(Page);
    for (const picker of pickers) {
      expect(screen.getByTestId(`test-picker-${picker}`)).toBeInTheDocument();
    }
    expect(screen.queryByTestId(form)).toBeNull();
  });

  it('shows the form once one of its tests is selected', () => {
    setContext([selected]);
    renderPage(Page);
    expect(screen.getByTestId(form)).toBeInTheDocument();
  });

  it('ticks a test through the shared selection', async () => {
    const toggleTest = vi.fn();
    setContext([], toggleTest);
    renderPage(Page);
    const picker = screen.getByTestId(`test-picker-${pickers[0]}`);
    await userEvent.click(picker.querySelector('input[type="checkbox"]') as HTMLInputElement);
    expect(toggleTest).toHaveBeenCalledTimes(1);
  });
});

// Every MEF test runs with the Y.1564 settings, so they must be there to see and change.
it.each(['mef_config', 'mef_perf', 'mef'])('shows the settings %s runs with', (test) => {
  setContext([test]);
  renderPage(ServiceTestPage);
  expect(screen.getByTestId('y1564-config-form')).toBeInTheDocument();
});
