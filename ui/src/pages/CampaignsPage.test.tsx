/**
 * The Campaigns page against a fake daemon: what a plan asks for, when it can be
 * started, how a campaign reads, and what can be done with one.
 */
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defaultRFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultRFC6349Config } from '../components/RFC6349ConfigForm';
import { defaultY1564Config } from '../components/Y1564ConfigForm';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import i18n from '../i18n';
import type { Campaign } from '../lib/campaigns';
import { useDscpStore } from '../stores/dscp-store';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { useVlanStore } from '../stores/vlan-store';
import { initialStats } from '../types/api';
import { PageActionsSlotContext } from '../ui/PageActions';
import { CampaignsPage } from './CampaignsPage';
import { campaign, eth0, outcome, saved } from './campaignFixtures';
import { renderWithQueries } from './runHistoryHarness';

interface Refusal {
  status: number;
  body: { code: string; message: string; field?: string };
}

const { daemon } = vi.hoisted(() => ({
  daemon: {
    licensed: true,
    devices: [] as unknown[],
    campaigns: [] as unknown[],
    leftOut: undefined as { count: number; folder: string } | undefined,
    sent: [] as { method: string; path: string; body: Record<string, unknown> | undefined }[],
    refuse: {} as Record<string, Refusal | undefined>,
  },
}));

vi.mock('../contexts/LicenseContext', () => ({
  useLicense: () => ({
    hasFeature: () => daemon.licensed,
    loading: false,
    status: { features: [] },
  }),
}));

vi.mock('../contexts/RoleContext', () => ({ useRole: () => ({ role: 'test_master' }) }));

vi.mock('../stores/auth-store', async (original) => ({
  ...(await original<object>()),
  authFetch: (path: string, init: RequestInit = {}): Promise<Response> => {
    const method = init.method ?? 'GET';
    const campaigns = daemon.campaigns as Campaign[];
    const refusal = daemon.refuse[`${method} ${path}`];
    if (method !== 'GET') {
      const body = init.body ? JSON.parse(String(init.body)) : undefined;
      daemon.sent.push({ method, path, body });
    }
    if (refusal) return Promise.resolve(Response.json(refusal.body, { status: refusal.status }));
    if (path === '/api/v1/devices') {
      return Promise.resolve(Response.json({ devices: daemon.devices, limit: 100 }));
    }
    const id = path.split('/')[4];
    const found = campaigns.find((c) => c.id === id);
    if (method === 'DELETE') {
      daemon.campaigns = campaigns.filter((c) => c !== found);
      return Promise.resolve(new Response(null, { status: 204 }));
    }
    if (path.endsWith('/cancel') && found) {
      found.status = 'cancelled';
      found.reason = 'The campaign was cancelled';
      return Promise.resolve(Response.json(found));
    }
    if (path === '/api/v1/interfaces/speed') {
      return Promise.resolve(Response.json({ mbps: 1000, source: 'entered' }));
    }
    if (path.endsWith('/report')) {
      return Promise.resolve(
        new Response('%PDF', { headers: { 'Content-Type': 'application/pdf' } }),
      );
    }
    if (method === 'POST') {
      const started = campaign('NEW', { status: 'running' });
      daemon.campaigns = [started, ...campaigns];
      return Promise.resolve(Response.json(started, { status: 201 }));
    }
    return Promise.resolve(
      Response.json(found ?? { campaigns, limit: 100, leftOut: daemon.leftOut }),
    );
  },
}));

async function open(
  overrides: Partial<AppContextValue> = {},
  slot: HTMLElement | null = null,
): Promise<void> {
  const context = {
    interfaces: eth0(1000),
    selectedInterface: 'eth0',
    setSelectedInterface: vi.fn(),
    stats: initialStats,
    onRefresh: vi.fn(),
    selectedTests: ['rfc2544_throughput', 'udp_probe'],
    rfc2544Config: defaultRFC2544Config,
    y1564Config: defaultY1564Config,
    rfc6349Config: defaultRFC6349Config,
    probeConfig: { frameSize: 128, count: 7, intervalMs: 50 },
    ...overrides,
  } as unknown as AppContextValue;
  renderWithQueries(
    <MemoryRouter>
      <AppContext.Provider value={context}>
        <PageActionsSlotContext.Provider value={slot}>
          <CampaignsPage />
        </PageActionsSlotContext.Provider>
      </AppContext.Provider>
    </MemoryRouter>,
  );
  await screen.findByTestId('campaign-new');
}

const start = (): HTMLElement => screen.getByTestId('campaign-start');

beforeEach(() => {
  Object.assign(daemon, {
    licensed: true,
    devices: [saved('a', 'Bergen', 11), saved('b', 'Oslo', 10)],
    campaigns: [],
    leftOut: undefined,
    sent: [],
    refuse: {},
  });
});

afterEach(async () => {
  cleanup();
  vi.restoreAllMocks();
  useFormSettingsStore.setState({ unusable: new Set() });
  useVlanStore.setState({ id: '', priority: 0, source: '' });
  useDscpStore.setState({ value: '' });
  await i18n.changeLanguage('en');
});

describe('planning a campaign', () => {
  it('starts the ticked tests, as they are set, against the chosen devices', async () => {
    await open();
    expect(screen.getByText('No campaigns yet')).toBeVisible();
    expect(screen.getByTestId('campaign-tests')).toHaveTextContent('RFC 2544: Throughput');
    expect(screen.getByTestId('campaign-tests')).toHaveTextContent('UDP Probe');
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Choose a device.');
    await userEvent.click(screen.getByTestId('campaign-device-b'));
    await userEvent.click(start());

    expect(await screen.findByTestId('campaign-detail')).toHaveTextContent('Running');
    expect(daemon.sent).toHaveLength(1);
    const { path, body } = daemon.sent[0] ?? {};
    expect(path).toBe('/api/v1/campaigns');
    expect(body).toMatchObject({
      deviceIds: ['b'],
      interface: 'eth0',
      tests: [
        { testType: 'rfc2544_throughput', config: { rfc2544: { frameSizes: expect.any(Array) } } },
        { testType: 'udp_probe', config: { probe: { count: 7 } } },
      ],
    });
    expect(body).not.toHaveProperty('startAt');
    expect(screen.getByTestId('campaign-device-b')).not.toBeChecked();
  });

  it('sends the frames with the VLAN and the DSCP value that are set, as Run does', async () => {
    useVlanStore.setState({ id: '100', priority: 5 });
    useDscpStore.setState({ value: '46' });
    await open();
    expect(screen.getByTestId('vlan-id-input')).toHaveValue('100');
    await userEvent.click(screen.getByTestId('campaign-device-b'));
    await userEvent.click(start());
    await waitFor(() => expect(daemon.sent).toHaveLength(1));
    expect(daemon.sent[0]?.body).toMatchObject({
      tests: [
        { config: { rfc2544: { vlanId: 100, vlanPriority: 5, dscp: 46 } } },
        { config: { probe: { vlanId: 100, vlanPriority: 5, dscp: 46 } } },
      ],
    });
  });

  it.each([
    ['VLAN', (): void => useVlanStore.setState({ id: '4095' })],
    ['DSCP value', (): void => useDscpStore.setState({ value: '64' })],
  ])('refuses a %s that does not exist', async (_, set) => {
    set();
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-b'));
    expect(start()).toBeDisabled();
  });

  it('chooses every device at once, in the order of the list', async () => {
    await open();
    await userEvent.click(screen.getByTestId('campaign-all-devices'));
    expect(screen.getByTestId('campaign-device-a')).toBeChecked();
    await userEvent.click(start());
    await waitFor(() => expect(daemon.sent[0]?.body?.deviceIds).toEqual(['a', 'b']));
  });

  it('has no choice of every device when there is one', async () => {
    daemon.devices = [saved('a', 'Bergen', 11)];
    await open();
    expect(screen.queryByTestId('campaign-all-devices')).toBeNull();
    expect(screen.getByTestId('campaign-device-a')).toBeVisible();
  });

  it('plans a start time in the browser’s own zone', async () => {
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    await userEvent.click(screen.getByTestId('campaign-later'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Choose a start time');
    await userEvent.type(screen.getByTestId('campaign-start-at'), '2030-01-02T22:00');
    expect(start()).toHaveTextContent('Schedule campaign');
    await userEvent.click(start());
    await waitFor(() =>
      expect(daemon.sent[0]?.body?.startAt).toBe(new Date(2030, 0, 2, 22).toISOString()),
    );
  });

  it('shows a start time the daemon refused at the field, and keeps the plan', async () => {
    daemon.refuse['POST /api/v1/campaigns'] = {
      status: 400,
      body: {
        code: 'invalid_input',
        message: 'The start time must be in the future.',
        field: 'startAt',
      },
    };
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    await userEvent.click(screen.getByTestId('campaign-later'));
    const field = screen.getByTestId('campaign-start-at');
    await userEvent.type(field, '2020-01-02T22:00');
    await userEvent.click(start());
    await waitFor(() => expect(field).toBeInvalid());
    expect(field).toHaveAccessibleDescription(expect.stringContaining('must be in the future'));
    expect(screen.getByTestId('campaign-device-a')).toBeChecked();
    expect(screen.queryByTestId('campaign-start-error')).toBeNull();
  });

  it('says why the daemon did not start it', async () => {
    daemon.refuse['POST /api/v1/campaigns'] = {
      status: 409,
      body: { code: 'session_conflict', message: 'A test is running.' },
    };
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    await userEvent.click(start());
    expect(await screen.findByTestId('campaign-start-error')).toHaveTextContent(
      'A test is running.',
    );
  });

  it.each(['rfc2889_broadcast', 'rfc6349_throughput'])(
    'needs paired devices for %s, and names those that are not',
    async (test) => {
      daemon.devices = [
        saved('a', 'Oslo', 10),
        { ...saved('b', 'Bergen', 11), pairing: { fingerprint: 'AB:CD' } },
      ];
      await open({ selectedTests: ['udp_probe', test] });
      await userEvent.click(screen.getByTestId('campaign-device-a'));
      expect(start()).toBeDisabled();
      expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Not paired: Oslo.');
      await userEvent.click(screen.getByTestId('campaign-later'));
      expect(start()).toBeDisabled();
      expect(screen.getByTestId('campaign-change-tests')).toHaveAttribute('href', '/tests/certify');
      await userEvent.click(screen.getByTestId('campaign-now'));
      await userEvent.click(screen.getByTestId('campaign-device-a'));
      await userEvent.click(screen.getByTestId('campaign-device-b'));
      expect(start()).toBeEnabled();
    },
  );

  it('asks for the link speed when the interface does not say it', async () => {
    const onRefresh = vi.fn();
    await open({ interfaces: eth0(), onRefresh });
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Enter the speed');
    await userEvent.type(screen.getByTestId('link-speed-input'), '1000{Enter}');
    await waitFor(() => expect(onRefresh).toHaveBeenCalled());
    expect(daemon.sent).toEqual([
      { method: 'POST', path: '/api/v1/interfaces/speed', body: { name: 'eth0', mbps: 1000 } },
    ]);
  });

  it('refuses a rate above what the link carries', async () => {
    const service = { selectedTests: ['y1564_config'] };
    await open({ ...service, interfaces: eth0(1) });
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Lower the rate');
    cleanup();
    await open({ ...service, interfaces: eth0(10_000) });
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeEnabled();
  });

  it('refuses settings that are marked with an error', async () => {
    useFormSettingsStore.setState({ unusable: new Set(['y1564']) });
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('Correct the settings');
  });

  it('waits for a running test, but lets a later start be planned', async () => {
    await open({ stats: { ...initialStats, testStatus: 'running' } });
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent('running');
    await userEvent.click(screen.getByTestId('campaign-later'));
    await userEvent.type(screen.getByTestId('campaign-start-at'), '2030-01-02T22:00');
    expect(start()).toBeEnabled();
  });

  it.each([
    ['no test is ticked', { selectedTests: [] }, 'Tick a test'],
    ['no interface is chosen', { selectedInterface: '' }, 'Choose a network interface'],
    [
      'a ticked test has no frame size',
      { rfc2544Config: { ...defaultRFC2544Config, frameSizes: [] } },
      'Tick a frame size',
    ],
  ])('cannot start while %s', async (_when, overrides, reason) => {
    await open(overrides);
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent(reason);
  });

  it('points to the devices when none is saved', async () => {
    daemon.devices = [];
    await open();
    expect(screen.getByTestId('campaign-add-devices')).toHaveAttribute('href', '/devices');
    expect(screen.queryByTestId('campaign-start')).toBeNull();
  });

  it('needs Pro to start, and says so', async () => {
    daemon.licensed = false;
    await open();
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaigns-need-pro')).toBeVisible();
  });
});

describe('reading a campaign', () => {
  const states: [Partial<CampaignDevice>, string][] = [
    [{ state: 'tested', verdict: 'pass' }, 'Passed'],
    [{ state: 'tested', verdict: 'fail', reason: 'too much loss' }, 'Failed'],
    [{ state: 'tested', verdict: 'inconclusive' }, 'No verdict'],
    [{ state: 'tested', verdict: 'error' }, 'Error'],
    [{ state: 'no_answer', verdict: 'error', reason: 'nothing came back' }, 'No answer'],
    [{ state: 'failed', verdict: 'error' }, 'Not tested'],
    [{ state: 'interrupted', verdict: 'inconclusive' }, 'Interrupted'],
    [{ state: 'not_run', verdict: 'inconclusive' }, 'Not run'],
    [{ state: 'waiting' }, 'Waiting'],
    [{ state: 'probing' }, 'Checking'],
    [{ state: 'testing' }, 'Testing'],
  ];

  it('says what each device came to and why, and only a tested pass is a pass', async () => {
    daemon.campaigns = [
      campaign('C', { verdict: 'error', devices: states.map(([d], i) => outcome(`d${i}`, d)) }),
    ];
    await open();
    await screen.findByTestId('campaign-detail');
    states.forEach(([device, label], i) => {
      const row = screen.getByTestId(`campaign-outcome-d${i}`);
      expect(row).toHaveTextContent(label);
      if (device.reason) expect(row).toHaveTextContent(device.reason);
      expect(within(row).queryAllByText('Passed')).toHaveLength(label === 'Passed' ? 1 : 0);
    });
    expect(screen.getByText(/does not prove which reflector/)).toBeVisible();
  });

  it('says how long it still waits for a port without a link', async () => {
    daemon.campaigns = [campaign('C', { status: 'running', noLinkSeconds: 7 })];
    await open();
    expect(await screen.findByTestId('no-link')).toHaveTextContent('up to 7 s more');
  });

  it.each([
    ['en', 'The campaign was cancelled', 'RFC 2544: Frame Loss: The peer returned no frames.'],
    [
      'es',
      'La campaña se canceló',
      'RFC 2544: Pérdida de Tramas: El par no devolvió ninguna trama.',
    ],
  ])('gives each reason in the page’s language (%s)', async (language, ended, prefix) => {
    await i18n.changeLanguage(language);
    daemon.campaigns = [
      campaign('A', {
        status: 'cancelled',
        verdict: 'inconclusive',
        reason: 'English of the campaign',
        why: { code: 'campaign_cancelled' },
        devices: [
          outcome('Oslo', {
            verdict: 'error',
            reason: 'rfc2544_frame_loss: English of the test',
            failure: { code: 'no_return' },
            failedTest: 'rfc2544_frame_loss',
          }),
          outcome('Bergen', { state: 'not_run', reason: 'A reason without a code' }),
        ],
      }),
    ];
    await open();
    const detail = await screen.findByTestId('campaign-detail');
    expect(within(detail).getByRole('alert')).toHaveTextContent(ended);
    const failed = within(detail).getByTestId('campaign-outcome-Oslo');
    expect(failed).toHaveTextContent(prefix);
    expect(detail).not.toHaveTextContent('English of');
    expect(within(detail).getByTestId('campaign-outcome-Bergen')).toHaveTextContent(
      'A reason without a code',
    );
  });

  it('shows the certificate of a paired device, and claims no less', async () => {
    const paired = outcome('Oslo', {
      verdict: 'pass',
      identity: 'certificate',
      fingerprint: 'AB:CD',
    });
    daemon.campaigns = [campaign('C', { devices: [paired] })];
    await open();
    expect(await screen.findByTestId('campaign-outcome-Oslo')).toHaveTextContent(
      'Certificate AB:CD',
    );
    expect(screen.queryByText(/does not prove which reflector/)).toBeNull();
  });

  it.each([
    [{ status: 'completed', verdict: 'pass' }, 'Passed'],
    [{ status: 'completed', verdict: 'fail' }, 'Failed'],
    [{ status: 'completed', verdict: 'error' }, 'Not passed'],
    [{ status: 'completed', verdict: 'inconclusive' }, 'No verdict'],
    [{ status: 'cancelled', verdict: 'inconclusive' }, 'Cancelled'],
    [{ status: 'interrupted', verdict: 'inconclusive' }, 'Interrupted'],
    [{ status: 'missed', verdict: 'inconclusive', reason: 'Stem was off' }, 'Missed'],
    [{ status: 'scheduled' }, 'Scheduled'],
    [{ status: 'scheduled', reason: 'A test is running.' }, 'Scheduled'],
    [{ status: 'running' }, 'Running'],
  ] as [Partial<Campaign>, string][])('reads %j as "%s"', async (overrides, label) => {
    daemon.campaigns = [campaign('C', { verdict: undefined, devices: [], ...overrides })];
    await open();
    const detail = await screen.findByTestId('campaign-detail');
    expect(detail).toHaveTextContent(label);
    if (overrides.reason) expect(detail).toHaveTextContent(overrides.reason);
    expect(within(screen.getByTestId('campaigns-table')).getByText(label)).toBeVisible();
  });

  it('says how long each device took, and guesses at none that has not ended', async () => {
    daemon.campaigns = [
      campaign('C', {
        status: 'running',
        verdict: undefined,
        startedAt: '2026-12-22T22:00:00Z',
        devices: [
          outcome('short', { startedAt: '2026-12-22T22:00:00Z', endedAt: '2026-12-22T22:04:05Z' }),
          outcome('long', { startedAt: '2026-12-22T22:05:00Z', endedAt: '2026-12-22T23:06:07Z' }),
          outcome('now', { state: 'testing', startedAt: '2026-12-22T23:07:00Z' }),
        ],
      }),
    ];
    await open();
    expect(await screen.findByTestId('campaign-outcome-short')).toHaveTextContent('4:05');
    expect(screen.getByTestId('campaign-outcome-long')).toHaveTextContent('1:01:07');
    expect(screen.getByTestId('campaign-outcome-now')).toHaveTextContent(/Testing$/);
    expect(screen.getByText('Time taken').nextSibling).toHaveTextContent('—');
  });

  it('shows the campaign that is chosen in the table', async () => {
    daemon.campaigns = [
      campaign('LATE', { startAt: '2026-12-23T22:00:00Z', devices: [outcome('Late', {})] }),
      campaign('EARLY', { startAt: '2026-12-21T22:00:00Z', devices: [outcome('Early', {})] }),
    ];
    await open();
    expect(await screen.findByTestId('campaign-outcome-Late')).toBeVisible();
    const rows = within(screen.getByTestId('campaigns-table')).getAllByRole('row');
    await userEvent.click(rows.at(-1) as HTMLElement);
    expect(await screen.findByTestId('campaign-outcome-Early')).toBeVisible();
  });

  it('shows a campaign started from elsewhere once refreshed', async () => {
    // The page's Refresh renders into the page header's slot.
    const slot = document.createElement('div');
    document.body.append(slot);
    daemon.campaigns = [];
    const onRefresh = vi.fn();
    await open({ onRefresh }, slot);
    expect(await screen.findByText('No campaigns yet')).toBeVisible();
    daemon.campaigns = [campaign('C')];
    await userEvent.click(screen.getByTestId('page-refresh'));
    expect(await screen.findByTestId('campaign-detail')).toBeVisible();
    expect(onRefresh).toHaveBeenCalledOnce();
    slot.remove();
  });
});

describe('what can be done with a campaign', () => {
  it('ends one that is running, once that is confirmed', async () => {
    daemon.campaigns = [campaign('C', { status: 'running', verdict: undefined })];
    await open();
    await userEvent.click(await screen.findByTestId('campaign-cancel'));
    let dialog = screen.getByRole('dialog', { name: 'End this campaign?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep it' }));
    expect(daemon.sent).toEqual([]);
    await userEvent.click(screen.getByTestId('campaign-cancel'));
    dialog = screen.getByRole('dialog', { name: 'End this campaign?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'End campaign' }));
    await waitFor(() =>
      expect(screen.getByTestId('campaign-detail')).toHaveTextContent('The campaign was cancelled'),
    );
    expect(daemon.sent).toEqual([
      { method: 'POST', path: '/api/v1/campaigns/C/cancel', body: undefined },
    ]);
  });

  it('deletes one that has ended, once that is confirmed', async () => {
    daemon.campaigns = [campaign('C')];
    await open();
    await userEvent.click(await screen.findByTestId('campaign-delete'));
    const dialog = screen.getByRole('dialog', { name: 'Delete this campaign?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete campaign' }));
    expect(await screen.findByText('No campaigns yet')).toBeVisible();
    expect(daemon.sent).toEqual([
      { method: 'DELETE', path: '/api/v1/campaigns/C', body: undefined },
    ]);
    expect(screen.queryByTestId('campaign-detail')).toBeNull();
  });

  it('makes one report of all its devices', async () => {
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:report');
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    daemon.campaigns = [campaign('C')];
    await open();
    await userEvent.click(await screen.findByTestId('campaign-report'));
    expect(screen.getByRole('dialog')).toHaveTextContent(
      `Campaign · ${new Date('2026-12-22T22:00:00Z').toLocaleString('en')}`,
    );
    await userEvent.click(screen.getByTestId('run-report-create'));
    await waitFor(() => expect(daemon.sent[0]?.path).toBe('/api/v1/campaigns/C/report'));
    expect(daemon.sent[0]?.body).toMatchObject({ language: 'en', paper: 'letter' });
  });

  it.each([
    { button: 'campaign-cancel', keep: 'Keep it', status: 'running' as const },
    { button: 'campaign-delete', keep: 'Cancel', status: 'completed' as const },
  ])('changes nothing when $button is not confirmed', async ({ button, keep, status }) => {
    daemon.campaigns = [campaign('C', { status })];
    await open();
    await userEvent.click(await screen.findByTestId(button));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: keep }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(daemon.sent).toEqual([]);
    expect(screen.getByTestId('campaign-detail')).toBeVisible();
  });

  it('makes no report when its dialog is closed', async () => {
    daemon.campaigns = [campaign('C')];
    await open();
    await userEvent.click(await screen.findByTestId('campaign-report'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel' }),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(daemon.sent).toEqual([]);
  });

  it('says why a campaign could not be ended', async () => {
    daemon.campaigns = [campaign('C', { status: 'running', verdict: undefined })];
    daemon.refuse['POST /api/v1/campaigns/C/cancel'] = {
      status: 409,
      body: { code: 'conflict', message: 'The campaign is not running.' },
    };
    await open();
    await userEvent.click(await screen.findByTestId('campaign-cancel'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'End campaign' }),
    );
    expect(await screen.findByTestId('campaigns-error')).toHaveTextContent('is not running');
  });

  it('says how many it cannot show and where, and never that there are none', async () => {
    daemon.leftOut = { count: 2, folder: '/var/lib/stem/campaigns' };
    await open();
    expect(await screen.findByTestId('campaigns-left-out')).toHaveTextContent(
      /^2 campaigns are not shown: another version of Stem .* \/var\/lib\/stem\/campaigns\.$/,
    );
    expect(screen.queryByTestId('campaigns-table')).toBeNull();
  });

  it('is in Spanish too', async () => {
    await i18n.changeLanguage('es');
    daemon.campaigns = [campaign('C', { status: 'scheduled', verdict: undefined })];
    await open();
    expect(await screen.findByTestId('campaign-detail')).toHaveTextContent('Programada');
    expect(screen.getByTestId('campaign-cancel')).toHaveTextContent('Terminar campaña');
    expect(screen.getByText(/no demuestra qué reflector es/)).toBeVisible();
  });
});
