import { render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import type { TestResult } from '../types/api';
import { TestResults } from './TestResults';
import type { TwoWayResult } from './TwoWayRates';

const rate = (mbps: number, changes: Partial<TwoWayResult['up']['asked']> = {}) => ({
  mbps,
  sentMbps: mbps,
  deliveredMbps: mbps,
  sent: 1_000_000,
  notSent: 0,
  received: 1_000_000,
  lossPct: 0,
  receiverDropped: 0,
  ...changes,
});

const show = (data: TwoWayResult, verdict: 'pass' | 'fail' | 'inconclusive'): void => {
  const result = {
    testType: 'two_way_throughput',
    module: 'certify',
    status: 'completed',
    verdict,
    steps: [
      {
        testType: 'two_way_throughput',
        module: 'certify',
        status: 'completed',
        result: { verdict, data },
      },
    ],
  } as unknown as TestResult;
  render(<TestResults testStatus="completed" result={result} />);
};

/** The figures of a trial, each as its name and its value in both directions. */
const rows = (name: 'asked' | 'held'): string[][] => {
  const shown = (direction: string, tag: 'dt' | 'dd'): string[] => {
    const list = within(screen.getByTestId(`two-way-${name}`)).getByRole('region', {
      name: direction,
    });
    return [...list.querySelectorAll(tag)].map((cell) =>
      (cell.textContent ?? '').replaceAll('\u00a0', ' '),
    );
  };
  const up = 'To the reflector';
  const down = 'From the reflector';
  expect(shown(down, 'dt')).toEqual(shown(up, 'dt'));
  return shown(up, 'dt').map((label, i) => [
    label,
    shown(up, 'dd')[i] ?? '',
    shown(down, 'dd')[i] ?? '',
  ]);
};

const notKept: TwoWayResult = {
  up: {
    asked: rate(100, {
      sentMbps: 99.8765,
      deliveredMbps: 80,
      sent: 998_765,
      notSent: 1_235,
      received: 800_000,
      lossPct: 19.90106,
      receiverDropped: null,
    }),
    held: rate(80),
  },
  down: { asked: rate(50, { receiverDropped: 7 }), held: rate(50) },
  sharedCapacity: true,
};

afterEach(() => i18n.changeLanguage('en'));

describe('the result of a two-way test', () => {
  it('shows what each direction sent, could not send and lost at the rates entered', () => {
    show(notKept, 'fail');
    expect(rows('asked')).toEqual([
      ['Target rate', '100 Mbps', '50 Mbps'],
      ['Rate sent', '99.88 Mbps', '50 Mbps'],
      ['Rate that arrived', '80 Mbps', '50 Mbps'],
      ['Frames sent', '998,765', '1,000,000'],
      ['Frames due but not sent, because the sender was too slow', '1,235', '0'],
      ['Frames that arrived', '800,000', '1,000,000'],
      ['Loss', '19.9011 %', '0 %'],
      ['Frames that the receiving computer dropped itself, in the whole trial', 'Not known', '7'],
    ]);
    expect(rows('held')[0]).toEqual(['Target rate', '80 Mbps', '50 Mbps']);
    expect(screen.getByText(/the two share something/)).toBeVisible();
  });

  it('shows one trial when both directions held at the rates entered', () => {
    const kept = { asked: rate(100), held: rate(100) };
    show({ up: kept, down: kept, sharedCapacity: false }, 'pass');
    expect(rows('asked')).toHaveLength(8);
    expect(screen.queryByTestId('two-way-held')).toBeNull();
    expect(screen.queryByText(/the two share something/)).toBeNull();
  });

  it('never shows a small loss as none', () => {
    show(
      {
        up: { asked: rate(100, { lossPct: 0.000001 }) },
        down: { asked: rate(100) },
        sharedCapacity: false,
      },
      'fail',
    );
    expect(rows('asked')[6]).toEqual(['Loss', '0.0001 %', '0 %']);
  });

  it.each([
    ['fail', true],
    ['inconclusive', false], // The verdict's own reason says it there.
  ] as const)('of %s says beside the table why no lower rates were found: %s', (verdict, said) => {
    show(
      {
        up: { asked: rate(100, { lossPct: 20 }) },
        down: { asked: rate(50) },
        sharedCapacity: false,
        notFound: { code: 'two_way_no_time' },
      },
      verdict,
    );
    const note = screen.queryByText(/^Which lower rates the path carries was not found\. .{20}/);
    expect(note !== null).toBe(said);
  });
});
