/**
 * The Campaigns page against a fake daemon: what a plan asks for, when it can be
 * started, how a campaign reads, and what can be done with one.
 */
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defaultRFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultY1564Config } from '../components/Y1564ConfigForm';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import i18n from '../i18n';
import type { Campaign, CampaignDevice } from '../lib/campaigns';
import { type InterfaceInfo, initialStats } from '../types/api';
import { CampaignsPage } from './CampaignsPage';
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
    return Promise.resolve(Response.json(found ?? { campaigns, limit: 100 }));
  },
}));

const saved = (id: string, name: string, host: number) => ({
  id,
  name,
  address: `192.0.2.${host}`,
  port: 3842,
  createdAt: '2026-12-22T10:00:00Z',
  updatedAt: '2026-12-22T10:00:00Z',
});

function outcome(id: string, device: Partial<CampaignDevice>): CampaignDevice {
  return {
    deviceId: id,
    name: id,
    address: '192.0.2.1',
    port: 3842,
    identity: 'address_only',
    state: 'tested',
    attempts: 1,
    ...device,
  };
}

function campaign(id: string, overrides: Partial<Campaign> = {}): Campaign {
  return {
    id,
    status: 'completed',
    verdict: 'pass',
    startAt: '2026-12-22T22:00:00Z',
    interface: 'eth0',
    deviceCount: 1,
    startedBy: 'admin',
    stemVersion: '0.56.0',
    stemCommit: 'abcdef0',
    tests: [],
    devices: [outcome('Oslo', { verdict: 'pass' })],
    ...overrides,
  };
}

async function open(overrides: Partial<AppContextValue> = {}): Promise<void> {
  const context = {
    interfaces: [{ name: 'eth0', mac: '', speed: 1000, approved: true }] as InterfaceInfo[],
    selectedInterface: 'eth0',
    setSelectedInterface: vi.fn(),
    stats: initialStats,
    onRefresh: vi.fn(),
    selectedTests: ['rfc2544_throughput', 'udp_probe'],
    rfc2544Config: defaultRFC2544Config,
    y1564Config: defaultY1564Config,
    probeConfig: { frameSize: 128, count: 7, intervalMs: 50 },
    ...overrides,
  } as unknown as AppContextValue;
  renderWithQueries(
    <MemoryRouter>
      <AppContext.Provider value={context}>
        <CampaignsPage />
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
    sent: [],
    refuse: {},
  });
});

afterEach(async () => {
  cleanup();
  vi.restoreAllMocks();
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

  it('leaves out the broadcast test, and says why before anything is sent', async () => {
    await open({ selectedTests: ['udp_probe', 'rfc2889_broadcast'] });
    await userEvent.click(screen.getByTestId('campaign-device-a'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-blocked-reason')).toHaveTextContent(
      'only the reflector this Stem is paired with answers it',
    );
    await userEvent.click(screen.getByTestId('campaign-later'));
    expect(start()).toBeDisabled();
    expect(screen.getByTestId('campaign-change-tests')).toHaveAttribute('href', '/tests/certify');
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

  it.each([
    [{ status: 'completed', verdict: 'pass' }, 'Passed'],
    [{ status: 'completed', verdict: 'fail' }, 'Failed'],
    [{ status: 'completed', verdict: 'error' }, 'Not passed'],
    [{ status: 'completed', verdict: 'inconclusive' }, 'No verdict'],
    [{ status: 'cancelled', verdict: 'inconclusive' }, 'Cancelled'],
    [{ status: 'interrupted', verdict: 'inconclusive' }, 'Interrupted'],
    [{ status: 'missed', verdict: 'inconclusive', reason: 'Stem was off' }, 'Missed'],
    [{ status: 'scheduled' }, 'Scheduled'],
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

  it('is in Spanish too', async () => {
    await i18n.changeLanguage('es');
    daemon.campaigns = [campaign('C', { status: 'scheduled', verdict: undefined })];
    await open();
    expect(await screen.findByTestId('campaign-detail')).toHaveTextContent('Programada');
    expect(screen.getByTestId('campaign-cancel')).toHaveTextContent('Terminar campaña');
    expect(screen.getByText(/No demuestra qué reflector es/)).toBeVisible();
  });
});
