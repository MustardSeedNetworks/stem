/**
 * The archetype's honest-state rule on stem's runs: `success` is optional on
 * the wire, and a run that recorded no verdict must not be shown as a pass.
 */
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useHistoryStore } from '../stores/history-store';
import { HistoryPage } from './HistoryPage';

const runs = [
  {
    id: 'passed',
    testType: 'RFC 2544 throughput',
    module: 'benchmark',
    status: 'completed',
    success: true,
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

    expect(within(row(/Y\.1564 service/)).getByText('No verdict recorded')).toBeTruthy();
    expect(within(row(/Y\.1564 service/)).queryByText('Passed')).toBeNull();
  });

  it('shows the selected run metrics in the detail card', async () => {
    render(<HistoryPage />);

    await userEvent.click(row(/RFC 2544 throughput/));

    expect(screen.getByTestId('history-detail')).toBeTruthy();
    expect(screen.getByText('940')).toBeTruthy();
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
