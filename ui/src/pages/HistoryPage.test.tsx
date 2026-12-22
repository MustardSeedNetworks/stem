/**
 * The archetype's honest-state rule on stem's runs: `verdict` is optional on
 * the wire, and a run that recorded no verdict must not be shown as a pass.
 */
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useHistoryStore } from '../stores/history-store';
import { PageActionsSlotContext } from '../ui/PageActions';
import { HistoryPage } from './HistoryPage';

const runs = [
  {
    id: 'passed',
    testType: 'RFC 2544 throughput',
    module: 'benchmark',
    status: 'completed',
    verdict: 'pass',
    completedAt: '2026-08-17T10:00:00Z',
    metrics: { throughput_mbps: 940 },
  },
  {
    id: 'no-verdict',
    testType: 'Y.1564 service',
    module: 'servicetest',
    status: 'completed',
    completedAt: '2026-08-17T11:00:00Z',
  },
];

describe('HistoryPage — list + detail', () => {
  beforeEach(() => {
    useHistoryStore.setState({ results: runs, lastRecorded: null });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  const row = (name: RegExp): HTMLElement =>
    within(screen.getByTestId('history-table')).getByRole('row', { name });

  it('says the verdict is missing for a run that recorded none, never passed', () => {
    render(<HistoryPage />);

    expect(within(row(/Y\.1564 service/)).getByText('No verdict')).toBeTruthy();
    expect(within(row(/Y\.1564 service/)).queryByText('Passed')).toBeNull();
  });

  it('shows the selected run metrics in the detail card', async () => {
    render(<HistoryPage />);

    await userEvent.click(row(/RFC 2544 throughput/));

    expect(screen.getByTestId('history-detail')).toBeTruthy();
    expect(screen.getByText('940')).toBeTruthy();
  });

  // Runs of a test type Stem no longer has keep the name they ran under
  // (stem#2522).
  it('shows a stored run of a removed test type under its old name', () => {
    useHistoryStore.setState({
      results: [
        {
          id: 'old',
          testType: 'tsn_timing',
          module: 'certify',
          status: 'completed',
          verdict: 'pass',
          completedAt: '2026-12-01T12:00:00Z',
        },
      ],
      lastRecorded: null,
    });
    render(<HistoryPage />);

    expect(within(row(/tsn_timing/)).getByText('Passed')).toBeVisible();
  });

  it('shows each test of the run with its verdict, limits and measurements', async () => {
    useHistoryStore.setState({
      results: [
        {
          id: 'plan',
          testType: 'tsn_latency, y1731_loss',
          module: 'certify, measure',
          status: 'error',
          verdict: 'fail',
          completedAt: '2026-08-17T12:00:00Z',
          steps: [
            {
              testType: 'tsn_latency',
              module: 'certify',
              status: 'failed',
              verdict: 'fail',
              reason: 'the service did not meet its acceptance criteria',
              criteria: { maxLatencyNs: 1_000_000 },
              metrics: { LatencyMaxNs: 2_194_537 },
            },
            { testType: 'y1731_loss', module: 'measure', status: 'skipped' },
          ],
        },
      ],
    });
    render(<HistoryPage />);

    expect(within(row(/tsn_latency, y1731_loss/)).getByText('Failed')).toBeVisible();
    const [latency, loss] = screen.getAllByTestId('history-step');
    expect(within(latency).getByText('Failed')).toBeVisible();
    expect(within(latency).getByText(/did not meet its acceptance criteria/)).toBeVisible();
    expect(within(latency).getByText('Acceptance criteria')).toBeVisible();
    expect(within(latency).getByText('1000000')).toBeVisible();
    expect(within(latency).getByText('2194537')).toBeVisible();
    expect(within(loss).getByText('Skipped')).toBeVisible();
  });

  it('exports every stored run, not only the filtered ones, as CSV', async () => {
    const blobs: Blob[] = [];
    vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => {
      blobs.push(blob as Blob);
      return 'blob:history';
    });
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => undefined);
    render(<HistoryPage />);

    await userEvent.click(screen.getByRole('radio', { name: /failed/i }));
    await userEvent.click(screen.getByTestId('history-export-csv'));

    expect(click).toHaveBeenCalledOnce();
    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toMatch(
      /^stem-history-\d{8}-\d{6}\.csv$/,
    );
    const lines = (await blobs[0].text()).trim().split('\r\n');
    expect(lines).toHaveLength(3);
    expect(lines[1]).toContain('RFC 2544 throughput');
  });

  it('says plainly that no run has completed, and offers no export', () => {
    useHistoryStore.setState({ results: [] });
    render(<HistoryPage />);

    expect(screen.getByText(/no test has completed yet/i)).toBeInTheDocument();

    expect(screen.queryByTestId('history-export-csv')).toBeNull();
    expect(screen.queryByTestId('history-export-json')).toBeNull();
  });
});

describe('HistoryPage — failed runs, durations and removal', () => {
  const failed = {
    id: 'failed',
    testType: 'Y.1731 delay',
    module: 'oam',
    status: 'failed',
    verdict: 'fail',
    error: 'peer MEP did not answer',
    startedAt: '2026-08-17T09:00:00Z',
    completedAt: '2026-08-17T09:02:05Z',
    duration: 125_000,
  };

  beforeEach(() => {
    window.localStorage.clear();
    useHistoryStore.setState({ results: [...runs, failed], lastRecorded: null });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  const table = (): HTMLElement => screen.getByTestId('history-table');
  const detail = (): HTMLElement => screen.getByTestId('history-detail');
  const field = (label: string): string | null | undefined =>
    within(detail()).getByText(label).nextElementSibling?.textContent;

  it('filters to failed runs and shows the failure in the detail card', async () => {
    render(<HistoryPage />);

    await userEvent.click(screen.getByRole('radio', { name: /failed \(1\)/i }));

    expect(within(table()).getAllByRole('row')).toHaveLength(2);
    expect(within(detail()).getByRole('heading', { name: 'Y.1731 delay' })).toBeVisible();
    expect(within(detail()).getByText('peer MEP did not answer')).toBeVisible();
    expect(field('Status')).toBe('failed');
  });

  it.each([
    [undefined, '—'],
    [850, '850ms'],
    [12_340, '12.3s'],
    [125_000, '2m 5s'],
  ])('shows a duration of %s ms as %s', (duration, shown) => {
    useHistoryStore.setState({ results: [{ ...failed, duration }] });
    render(<HistoryPage />);
    expect(field('Duration')).toBe(shown);
  });

  it('shows a dash for a run with no recorded status or times', () => {
    useHistoryStore.setState({
      results: [{ id: 'bare', testType: 'Bare run', module: 'benchmark', status: '' }],
    });
    render(<HistoryPage />);
    expect(field('Status')).toBe('—');
    expect(field('Started')).toBe('—');
    expect(field('Completed')).toBe('—');
  });

  it('deletes only the selected run after confirmation', async () => {
    render(<HistoryPage />);
    await userEvent.click(within(table()).getByRole('row', { name: /Y\.1731 delay/ }));

    await userEvent.click(screen.getByTestId('history-delete-run'));
    expect(screen.getByRole('dialog', { name: 'Delete this run?' })).toBeVisible();
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete run' }),
    );

    expect(useHistoryStore.getState().results.map((r) => r.id)).toEqual(['passed', 'no-verdict']);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps every run when the delete is cancelled', async () => {
    render(<HistoryPage />);
    await userEvent.click(screen.getByTestId('history-delete-run'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel' }),
    );

    expect(useHistoryStore.getState().results).toHaveLength(3);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('clears the whole history after confirmation', async () => {
    render(<HistoryPage />);
    await userEvent.click(screen.getByTestId('history-clear'));
    expect(screen.getByRole('dialog', { name: 'Clear all history?' })).toBeVisible();
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Clear history' }),
    );

    expect(useHistoryStore.getState().results).toEqual([]);
    expect(screen.getByText(/no test has completed yet/i)).toBeInTheDocument();
  });

  it('exports every run as JSON', async () => {
    const blobs: Blob[] = [];
    vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => {
      blobs.push(blob as Blob);
      return 'blob:history';
    });
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => undefined);
    render(<HistoryPage />);

    await userEvent.click(screen.getByTestId('history-export-json'));

    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toMatch(
      /^stem-history-\d{8}-\d{6}\.json$/,
    );
    const exported = JSON.parse(await (blobs[0] as Blob).text()) as unknown;
    expect(JSON.stringify(exported)).toContain('peer MEP did not answer');
  });

  it('sorts by test name and by verdict when a column header is chosen', async () => {
    render(<HistoryPage />);
    const firstCell = (): string | null | undefined =>
      within(table()).getAllByRole('row')[1]?.querySelector('td')?.textContent;

    await userEvent.click(within(table()).getByRole('button', { name: /^Test/ }));
    expect(firstCell()).toBe('RFC 2544 throughput');

    await userEvent.click(within(table()).getByRole('button', { name: /^Verdict/ }));
    expect(firstCell()).toBe('Y.1731 delay');
  });

  it.each([
    ['Test', ['RFC 2544 throughput', 'Y.1564 service', 'Y.1731 delay']],
    // By the label shown, not the module id: this order is not the ids'.
    ['Module', ['Y.1731 delay', 'Y.1564 service', 'RFC 2544 throughput']],
    ['Verdict', ['Y.1731 delay', 'Y.1564 service', 'RFC 2544 throughput']],
  ])('sorts the runs by %s', async (column, order) => {
    render(<HistoryPage />);

    await userEvent.click(within(table()).getByRole('button', { name: new RegExp(column) }));

    const shown = within(table())
      .getAllByRole('row')
      .slice(1)
      .map((r) => order.find((name) => r.textContent?.includes(name)));
    expect(shown).toEqual(order);
  });

  it('shows runs another tab recorded once refreshed', async () => {
    // The page's Refresh renders into the page header's slot.
    const slot = document.createElement('div');
    document.body.append(slot);
    render(
      <PageActionsSlotContext.Provider value={slot}>
        <HistoryPage />
      </PageActionsSlotContext.Provider>,
    );
    window.localStorage.setItem(
      'stem-result-history',
      JSON.stringify([{ ...failed, id: 'other-tab', testType: 'TSN latency' }]),
    );
    expect(screen.queryByText('TSN latency')).toBeNull();

    await userEvent.click(screen.getByTestId('page-refresh'));

    expect(within(table()).getByText('TSN latency')).toBeVisible();
    slot.remove();
  });
});
