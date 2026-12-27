/**
 * The archetype's honest-state rule on stem's runs: `verdict` is optional on
 * the wire, and a run that recorded no verdict must not be shown as a pass.
 */
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import inconclusiveRuns from '../../../tests/fixtures/inconclusive-runs.json';
import i18n from '../i18n';
import { historyToCsv } from '../lib/history-export';
import { fetchRuns } from '../lib/runHistory';
import { PageActionsSlotContext } from '../ui/PageActions';
import { HistoryPage } from './HistoryPage';
import {
  FakeRunHistory,
  renderWithQueries,
  type StoredRecord,
  storedRun,
} from './runHistoryHarness';

let daemon: FakeRunHistory;

const inconclusive = inconclusiveRuns as unknown as StoredRecord[];

vi.mock('../stores/auth-store', () => ({
  authFetch: (input: string, init?: RequestInit) => daemon.fetch(input, init),
}));

vi.mock('../contexts/LicenseContext', () => ({
  useLicense: () => ({ loading: false, status: null, hasFeature: () => true }),
}));

const passed = storedRun({
  id: 'passed',
  testType: 'RFC 2544 throughput',
  verdict: 'pass',
  completedAt: '2026-08-17T10:00:00Z',
  interface: 'eth1',
  peer: '192.0.2.2',
  peerPort: 3842,
  startedBy: 'admin',
  result: { status: 'completed', data: { throughput_mbps: 940 } },
});
const noVerdict = storedRun({
  id: 'no-verdict',
  testType: 'Y.1564 service',
  module: 'servicetest',
  completedAt: '2026-08-17T11:00:00Z',
});
const failed = storedRun({
  id: 'failed',
  testType: 'Y.1731 delay',
  module: 'oam',
  status: 'failed',
  verdict: 'fail',
  error: 'peer MEP did not answer',
  completedAt: '2026-08-17T09:02:05Z',
  duration: 125_000,
});

const table = (): HTMLElement => screen.getByTestId('history-table');
const detail = (): HTMLElement => screen.getByTestId('history-detail');
const row = (name: RegExp): HTMLElement => within(table()).getByRole('row', { name });
const field = (label: string): string | null | undefined =>
  within(detail()).getByText(label).nextElementSibling?.textContent;

async function renderHistory(): Promise<void> {
  renderWithQueries(<HistoryPage />);
  await screen.findByTestId('history-table');
}

async function confirmIn(dialogButton: string): Promise<void> {
  await userEvent.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: dialogButton }),
  );
}

/** What the page's downloads would have saved. */
function captureDownloads(): { blobs: Blob[]; names: () => string[] } {
  const blobs: Blob[] = [];
  vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => {
    blobs.push(blob as Blob);
    return 'blob:history';
  });
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
  return {
    blobs,
    names: () => click.mock.contexts.map((link) => (link as HTMLAnchorElement).download),
  };
}

beforeEach(() => {
  daemon = new FakeRunHistory([noVerdict, passed, failed]);
});

afterEach(async () => {
  cleanup();
  await i18n.changeLanguage('en');
  vi.restoreAllMocks();
});

describe('HistoryPage — runs it cannot show', () => {
  it('says how many there are and where, and never that there are none', async () => {
    daemon = new FakeRunHistory([]);
    daemon.leftOut = { count: 2, folder: '/var/lib/stem/runs' };
    renderWithQueries(<HistoryPage />);

    expect(await screen.findByTestId('history-left-out')).toHaveTextContent(
      /^2 runs are not shown: another version of Stem .* \/var\/lib\/stem\/runs\.$/,
    );
    expect(screen.queryByText('No runs yet')).toBeNull();
  });

  it('says so beside the runs it shows, in Spanish too', async () => {
    await i18n.changeLanguage('es');
    daemon.leftOut = { count: 1, folder: '/var/lib/stem/runs' };
    await renderHistory();

    expect(screen.getByTestId('history-left-out')).toHaveTextContent(/^No se muestra 1 ejecución/);
  });
});

describe('HistoryPage — list + detail', () => {
  it('says the verdict is missing for a run that recorded none, never passed', async () => {
    await renderHistory();

    expect(within(row(/Y\.1564 service/)).getByText('No verdict')).toBeTruthy();
    expect(within(row(/Y\.1564 service/)).queryByText('Passed')).toBeNull();
  });

  it('reads the selected run’s measurements and says where it ran', async () => {
    await renderHistory();
    await userEvent.click(row(/RFC 2544 throughput/));

    expect(await within(detail()).findByText('940')).toBeVisible();
    expect(field('Interface')).toBe('eth1');
    expect(field('Reflector')).toBe('192.0.2.2:3842');
    expect(field('Started by')).toBe('admin');
    expect(field('Stem version')).toBe('0.55.0');
  });

  it('says whether the driver or the operator gave the link speed', async () => {
    const run = { testType: 'RFC 2544 throughput', completedAt: '2026-08-17T10:00:00Z' };
    daemon = new FakeRunHistory([
      storedRun({ ...run, id: 'typed', linkSpeed: { mbps: 1000, source: 'entered' } }),
    ]);
    await renderHistory();
    expect(field('Link speed')).toBe('1000 Mbps, entered by the operator');

    cleanup();
    daemon = new FakeRunHistory([
      storedRun({ ...run, id: 'read', linkSpeed: { mbps: 1000, source: 'reported' } }),
    ]);
    await renderHistory();
    expect(field('Link speed')).toBe('1000 Mbps, reported by the driver');

    cleanup();
    daemon = new FakeRunHistory([
      storedRun({
        ...run,
        id: 'lowered',
        linkSpeed: { mbps: 100, source: 'entered', portMbps: 1000 },
      }),
    ]);
    await renderHistory();
    expect(field('Link speed')).toBe(
      '100 Mbps, entered by the operator; the port reports 1000 Mbps',
    );

    cleanup();
    daemon = new FakeRunHistory([
      storedRun({
        ...run,
        id: 'made-up',
        linkSpeed: { mbps: 5000, source: 'virtual', limit: 'halfDuplex', tagBytes: 4 },
      }),
    ]);
    await renderHistory();
    expect(field('Link speed')).toBe(
      '5000 Mbps, reported by a virtual card. Half duplex: frames come back over the same link, so half its speed counts. VLAN: each frame carries 4 more bytes.',
    );
  });

  it('says which packet path each test took, and that two paths cannot be compared', async () => {
    const xdp = {
      path: 'xdp',
      xdpAttach: 'native',
      zeroCopy: true,
      inKernelReflect: false,
      queues: 1,
      realtime: true,
      fallbackReason: null,
      detail: '',
    } as const;
    const slower = { ...xdp, path: 'af_packet', xdpAttach: null, zeroCopy: false } as const;
    const step = { testType: 'udp_probe', module: 'measure', status: 'passed' } as const;
    daemon = new FakeRunHistory([
      storedRun({
        id: 'two-paths',
        testType: 'udp_probe',
        completedAt: '2026-08-17T10:00:00Z',
        result: {
          status: 'completed',
          packetPathsDiffer: true,
          steps: [
            { ...step, result: { status: 'completed', packetPath: xdp } },
            { ...step, result: { status: 'completed', packetPath: slower } },
          ],
        },
      }),
    ]);
    await renderHistory();
    const paths = await within(detail()).findAllByTestId('test-packet-path');
    expect(paths.map((path) => path.textContent)).toEqual([
      'Packet path in the test computer: XDP (native, zero-copy)',
      'Packet path in the test computer: AF_PACKET',
    ]);
    expect(within(detail()).getByTestId('paths-differ')).toBeVisible();
  });

  it('makes the report of the run that was picked, not of the newest', async () => {
    daemon.runs = [noVerdict, passed];
    captureDownloads();
    const fetched = vi.spyOn(daemon, 'fetch');
    await renderHistory();
    await userEvent.click(row(/RFC 2544 throughput/));
    await userEvent.click(within(detail()).getByRole('button', { name: 'Create report' }));
    const dialog = screen.getByRole('dialog', { name: 'Create a PDF report' });
    expect(within(dialog).getByTestId('run-report-subject')).toHaveTextContent(
      `RFC 2544 throughput · ${new Date('2026-08-17T10:00:00Z').toLocaleString('en')}`,
    );

    fetched.mockResolvedValue(new Response('%PDF-1.7'));
    await userEvent.click(within(dialog).getByTestId('run-report-create'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const asked = fetched.mock.calls.filter(([, init]) => init?.method === 'POST');
    expect(asked.map(([url]) => url)).toEqual(['/api/v1/runs/passed/report']);
  });

  it('offers a report of the selected run, and none of a reflector run', async () => {
    daemon.runs = [
      passed,
      storedRun({ id: 'reflector', testType: 'reflect', module: 'reflector', status: 'stopped' }),
    ];
    await renderHistory();
    await userEvent.click(row(/RFC 2544 throughput/));
    await userEvent.click(within(detail()).getByRole('button', { name: 'Create report' }));
    const dialog = screen.getByRole('dialog', { name: 'Create a PDF report' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();

    await userEvent.click(row(/reflect/));
    expect(within(detail()).queryByRole('button', { name: 'Create report' })).toBeNull();
  });

  // Runs of a test type Stem no longer has keep the name they ran under
  // (stem#2522).
  it('shows a stored run of a removed test type under its old name', async () => {
    daemon.runs = [
      storedRun({ id: 'old', testType: 'tsn_timing', module: 'certify', verdict: 'pass' }),
    ];
    await renderHistory();
    expect(within(row(/tsn_timing/)).getByText('Passed')).toBeVisible();
  });

  // The runs of internal/api's TestAnInconclusiveRunNeverSaysThatItPassed, one of every
  // test type.
  it.each(inconclusive)('never says that an inconclusive $testType run passed', async (run) => {
    daemon.runs = [run];
    await renderHistory();
    await userEvent.click(within(table()).getAllByRole('row')[1] as HTMLElement);
    const reason = run.result?.steps?.[0]?.result?.message ?? 'no reason';
    await waitFor(() => expect(detail().textContent).toContain(reason));
    for (const shown of [table(), detail()]) {
      expect(shown.textContent).toContain('No verdict');
      expect(shown.textContent).not.toMatch(/pass/i);
    }
    const { runs } = await fetchRuns({ results: true });
    expect(historyToCsv(runs)).toContain('INCONCLUSIVE');
    expect(historyToCsv(runs)).not.toMatch(/pass/i);
  });

  it('shows a run of an earlier version as not judged, with why and what it measured', async () => {
    const why = 'recorded by Stem 0.55.0, before limits were judged this way; run the test again';
    daemon.runs = [
      storedRun({
        id: 'old',
        testType: 'y1564_config',
        verdict: 'notJudged',
        error: why,
        result: {
          status: 'completed',
          verdict: 'notJudged',
          steps: [
            {
              testType: 'y1564_config',
              module: 'servicetest',
              status: 'notJudged',
              result: {
                status: 'completed',
                verdict: 'notJudged',
                message: why,
                data: { steps: [{ flrPct: 0.125 }] },
              },
            },
          ],
        },
      }),
    ];
    await renderHistory();
    expect(within(row(/y1564_config/)).getByText('Not judged')).toBeVisible();
    await waitFor(() => expect(within(detail()).getByText('0.125')).toBeVisible());
    expect(within(detail()).getAllByText(why)).toHaveLength(2);
    expect(detail().textContent).not.toMatch(/pass|fail/i);
    const csv = historyToCsv((await fetchRuns({ results: true })).runs);
    expect(csv).toContain('NOT JUDGED');
    expect(csv).toContain(why);
    expect(csv).toContain('0.125');
  });

  it("gives the reasons of a run in the page's language", async () => {
    const failure = { code: 'no_return' };
    daemon.runs = [
      storedRun({
        id: 'silent',
        testType: 'udp_probe',
        status: 'error',
        verdict: 'error',
        error: 'English.',
        failure,
        result: {
          status: 'error',
          steps: [
            {
              testType: 'udp_probe',
              module: 'measure',
              status: 'failed',
              error: 'English.',
              failure,
            },
          ],
        },
      }),
    ];
    await i18n.changeLanguage('es');
    await renderHistory();
    const { message } = i18n.getResourceBundle('es', 'failures').no_return;
    await waitFor(() => expect(within(detail()).getAllByText(message)).toHaveLength(2));
    expect(detail()).not.toHaveTextContent('English.');
  });

  it('shows each test of the run with its verdict, limits and measurements', async () => {
    daemon.runs = [
      storedRun({
        id: 'plan',
        testType: 'tsn_latency, udp_probe',
        module: 'certify, measure',
        status: 'error',
        verdict: 'fail',
        result: {
          status: 'error',
          steps: [
            {
              testType: 'tsn_latency',
              module: 'certify',
              status: 'failed',
              error: 'the service did not meet its acceptance criteria',
              result: {
                status: 'completed',
                verdict: 'fail',
                criteria: { maxLatencyNs: 1_000_000 },
                data: { latencyMaxNs: 2_194_537 },
              },
            },
            { testType: 'udp_probe', module: 'measure', status: 'skipped' },
          ],
        },
      }),
    ];
    await renderHistory();

    expect(within(row(/tsn_latency, udp_probe/)).getByText('Failed')).toBeVisible();
    const [latency, loss] = await screen.findAllByTestId('history-step');
    expect(within(latency).getByText('Failed')).toBeVisible();
    expect(within(latency).getByText(/did not meet its acceptance criteria/)).toBeVisible();
    expect(within(latency).getByText('Acceptance criteria')).toBeVisible();
    expect(within(latency).getByText('1000000')).toBeVisible();
    expect(within(latency).getByText('2194537')).toBeVisible();
    expect(within(loss).getByText('Skipped')).toBeVisible();
  });

  it('exports every stored run with its measurements, not only the filtered ones', async () => {
    const downloads = captureDownloads();
    await renderHistory();

    await userEvent.click(screen.getByRole('radio', { name: /failed/i }));
    await userEvent.click(screen.getByTestId('history-export-csv'));

    await waitFor(() => expect(downloads.blobs).toHaveLength(1));
    expect(downloads.names()[0]).toMatch(/^stem-history-\d{8}-\d{6}\.csv$/);
    const lines = (await downloads.blobs[0].text()).trim().split('\r\n');
    expect(lines).toHaveLength(4);
    expect(lines[0]).toContain('throughput_mbps');
    expect(lines[2]).toMatch(/RFC 2544 throughput.*940$/);
  });

  it('exports every run as JSON', async () => {
    const downloads = captureDownloads();
    await renderHistory();

    await userEvent.click(screen.getByTestId('history-export-json'));

    await waitFor(() => expect(downloads.blobs).toHaveLength(1));
    expect(downloads.names()[0]).toMatch(/^stem-history-\d{8}-\d{6}\.json$/);
    expect(JSON.parse(await downloads.blobs[0].text())).toMatchObject([
      { id: 'no-verdict' },
      { id: 'passed', metrics: { throughput_mbps: 940 } },
      { error: 'peer MEP did not answer' },
    ]);
  });

  it('says plainly that no run has completed, and offers no export', async () => {
    daemon.runs = [];
    renderWithQueries(<HistoryPage />);

    expect(await screen.findByText(/no test has completed yet/i)).toBeInTheDocument();
    expect(screen.queryByTestId('history-export-csv')).toBeNull();
    expect(screen.queryByTestId('history-export-json')).toBeNull();
  });

  it('reports a history it could not read, and does not call it empty', async () => {
    daemon.failure = { status: 500, message: 'The run history is unreadable.' };
    renderWithQueries(<HistoryPage />);

    expect(await screen.findByText('The run history is unreadable.')).toBeVisible();
    expect(screen.queryByText(/no test has completed yet/i)).toBeNull();
  });
});

describe('HistoryPage — failed runs, durations and removal', () => {
  it('filters to failed runs and shows the failure in the detail card', async () => {
    await renderHistory();

    await userEvent.click(screen.getByRole('radio', { name: /failed \(1\)/i }));

    expect(within(table()).getAllByRole('row')).toHaveLength(2);
    expect(within(detail()).getByRole('heading', { name: 'Y.1731 delay' })).toBeVisible();
    expect(within(detail()).getByText('peer MEP did not answer')).toBeVisible();
    expect(field('Status')).toBe('failed');
  });

  it.each([
    [850, '850ms'],
    [12_340, '12.3s'],
    [125_000, '2m 5s'],
  ])('shows a duration of %s ms as %s', async (duration, shown) => {
    daemon.runs = [{ ...failed, duration }];
    await renderHistory();
    expect(field('Duration')).toBe(shown);
  });

  it('shows a dash for what a reflector the daemon started does not have', async () => {
    daemon.runs = [storedRun({ id: 'reflect', testType: 'reflect', status: 'stopped' })];
    await renderHistory();
    expect(field('Reflector')).toBe('—');
    expect(field('Started by')).toBe('—');
  });

  it('names the API token a run was started with', async () => {
    daemon.runs = [{ ...failed, startedBy: 'admin', apiToken: 'nightly' }];
    await renderHistory();
    expect(field('Started by')).toBe('admin, with the API token nightly');
  });

  it('deletes only the selected run after confirmation', async () => {
    await renderHistory();
    await userEvent.click(row(/Y\.1731 delay/));

    await userEvent.click(screen.getByTestId('history-delete-run'));
    expect(screen.getByRole('dialog', { name: 'Delete this run?' })).toBeVisible();
    await confirmIn('Delete run');

    await waitFor(() => expect(within(table()).queryByText('Y.1731 delay')).toBeNull());
    expect(daemon.runs.map((run) => run.id)).toEqual(['no-verdict', 'passed']);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps every run when the delete is cancelled', async () => {
    await renderHistory();
    await userEvent.click(screen.getByTestId('history-delete-run'));
    await confirmIn('Cancel');

    expect(daemon.runs).toHaveLength(3);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says why a run could not be deleted', async () => {
    await renderHistory();
    await userEvent.click(screen.getByTestId('history-delete-run'));
    daemon.failure = { status: 500, message: 'The run could not be deleted.' };
    await confirmIn('Delete run');

    expect(await screen.findByText('The run could not be deleted.')).toBeVisible();
  });

  it('clears the whole history only after confirmation', async () => {
    await renderHistory();
    await userEvent.click(screen.getByTestId('history-clear'));
    expect(screen.getByRole('dialog', { name: 'Clear all history?' })).toHaveTextContent(
      'for everyone who uses it',
    );
    expect(daemon.runs).toHaveLength(3);
    await confirmIn('Clear history');

    expect(await screen.findByText(/no test has completed yet/i)).toBeInTheDocument();
    expect(daemon.runs).toEqual([]);
  });

  it.each([
    ['Test', ['RFC 2544 throughput', 'Y.1564 service', 'Y.1731 delay']],
    // By the label shown, not the module id: this order is not the ids'.
    ['Module', ['Y.1731 delay', 'Y.1564 service', 'RFC 2544 throughput']],
    ['Verdict', ['Y.1731 delay', 'Y.1564 service', 'RFC 2544 throughput']],
  ])('sorts the runs by %s', async (column, order) => {
    await renderHistory();

    await userEvent.click(within(table()).getByRole('button', { name: new RegExp(column) }));

    const shown = within(table())
      .getAllByRole('row')
      .slice(1)
      .map((r) => order.find((name) => r.textContent?.includes(name)));
    expect(shown).toEqual(order);
  });

  it('shows runs started from elsewhere once refreshed', async () => {
    // The page's Refresh renders into the page header's slot.
    const slot = document.createElement('div');
    document.body.append(slot);
    renderWithQueries(
      <PageActionsSlotContext.Provider value={slot}>
        <HistoryPage />
      </PageActionsSlotContext.Provider>,
    );
    await screen.findByTestId('history-table');
    daemon.runs = [storedRun({ id: 'other', testType: 'TSN latency' }), ...daemon.runs];
    expect(screen.queryByText('TSN latency')).toBeNull();

    await userEvent.click(screen.getByTestId('page-refresh'));

    expect(await within(table()).findByText('TSN latency')).toBeVisible();
    slot.remove();
  });
});
