import { act, render, screen, within } from '@testing-library/react';
import type { ReactElement } from 'react';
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
  delayGrowthMs: 0,
  seconds: 60,
  ...changes,
});

type Verdict = 'pass' | 'fail' | 'inconclusive';

const table = (data: TwoWayResult, verdict: Verdict): ReactElement => {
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
  return <TestResults testStatus="completed" result={result} />;
};

const show = (data: TwoWayResult, verdict: Verdict) => render(table(data, verdict));

/** The figures of a trial, each as its name and its value in both directions. */
const rows = (
  name: 'asked' | 'held',
  up = 'To the reflector',
  down = 'From the reflector',
): string[][] => {
  const shown = (direction: string, tag: 'dt' | 'dd'): string[] => {
    const list = within(screen.getByTestId(`two-way-${name}`)).getByRole('region', {
      name: direction,
    });
    return [...list.querySelectorAll(tag)].map((cell) =>
      (cell.textContent ?? '').replaceAll('\u00a0', ' '),
    );
  };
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
      delayGrowthMs: null,
    }),
    held: rate(80),
  },
  down: { asked: rate(50, { receiverDropped: 7, delayGrowthMs: 181.6 }), held: rate(50) },
  sharedCapacity: true,
  repeated: 2,
  noticedPct: 0.1334,
};

afterEach(() => i18n.changeLanguage('en'));

describe('the result of a two-way test', () => {
  it('shows what each direction sent, could not send and lost at the rates entered', () => {
    show(notKept, 'fail');
    expect(rows('asked')).toEqual([
      ['Target rate', '100 Mbps', '50 Mbps'],
      ['Rate sent', '99.88 Mbps', '50 Mbps'],
      ['Rate that arrived', '80 Mbps', '50 Mbps'],
      ['Measured time', '60 s', '60 s'],
      ['Frames sent', '998,765', '1,000,000'],
      ['Frames due but not sent, because the sender was too slow', '1,235', '0'],
      ['Frames that arrived', '800,000', '1,000,000'],
      ['Loss', '19.9011 %', '0 %'],
      ['Frames that the receiving computer dropped itself, in the whole trial', 'Not known', '7'],
      ['How much longer the last frames took than the first', 'Not known', '182 ms'],
    ]);
    expect(rows('held')[0]).toEqual(['Target rate', '80 Mbps', '50 Mbps']);
    expect(screen.getByText(/the two share something/)).toBeVisible();
    expect(screen.getByText(/at least 0\.14% above/)).toBeVisible();
    expect(screen.getByText(/came later and later: 2\./)).toBeVisible();
  });

  it('shows one trial when both directions held at the rates entered', () => {
    const kept = { asked: rate(100), held: rate(100) };
    show({ up: kept, down: kept, sharedCapacity: false, repeated: 0, noticedPct: 0.13 }, 'pass');
    expect(rows('asked')).toHaveLength(10);
    expect(screen.queryByTestId('two-way-held')).toBeNull();
    expect(screen.queryByText(/the two share something/)).toBeNull();
    expect(screen.queryByText(/came later and later/)).toBeNull();
  });

  it('never shows a small loss as none', () => {
    show(
      {
        up: { asked: rate(100, { lossPct: 0.000001 }) },
        down: { asked: rate(100) },
        sharedCapacity: false,
        repeated: 0,
      },
      'fail',
    );
    expect(rows('asked')[7]).toEqual(['Loss', '0.0001 %', '0 %']);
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
        repeated: 0,
        notFound: { code: 'two_way_no_time' },
      },
      verdict,
    );
    const note = screen.queryByText(/^Which lower rates the path carries was not found\. .{20}/);
    expect(note !== null).toBe(said);
  });

  it('shows a delay that shrank by less than half a millisecond as 0', () => {
    const steady = { asked: rate(100, { delayGrowthMs: -0.3 }) };
    show({ up: steady, down: steady, sharedCapacity: false, repeated: 0 }, 'pass');
    expect(rows('asked').at(-1)?.slice(1)).toEqual(['0 ms', '0 ms']);
  });

  it.each([
    [5, /only in trials of 5 s: not confirmed, so not a result/],
    [60, /Held together for 60 s, but no higher rate could be checked: not a result/],
  ])('names rates that held for %i s when the search could not end', (seconds, title) => {
    const short = { asked: rate(100), unconfirmed: rate(80, { seconds }) };
    show(
      {
        up: short,
        down: short,
        sharedCapacity: false,
        repeated: 0,
        notFound: { code: 'two_way_no_time' },
      },
      'inconclusive',
    );
    expect(screen.queryByTestId('two-way-held')).toBeNull();
    expect(screen.getByText(title)).toBeVisible();
    expect(rows('unconfirmed')).toContainEqual(['Target rate', '80 Mbps', '80 Mbps']);
    expect(rows('unconfirmed')).toContainEqual(['Measured time', `${seconds} s`, `${seconds} s`]);
    expect(screen.queryByText(/This run could notice/)).toBeNull();
  });

  it('changes to Spanish while it is on screen, with its numbers and its reason', async () => {
    show({ ...notKept, notFound: { code: 'two_way_no_time' } }, 'fail');
    await act(() => i18n.changeLanguage('es'));
    expect(rows('asked', 'Hacia el reflector', 'Desde el reflector')).toEqual([
      ['Tasa objetivo', '100 Mbps', '50 Mbps'],
      ['Tasa enviada', '99,88 Mbps', '50 Mbps'],
      ['Tasa que llegó', '80 Mbps', '50 Mbps'],
      ['Tiempo medido', '60 s', '60 s'],
      ['Tramas enviadas', '998.765', '1.000.000'],
      ['Tramas previstas que no se enviaron porque el emisor era demasiado lento', '1235', '0'],
      ['Tramas que llegaron', '800.000', '1.000.000'],
      ['Pérdida', '19,9011 %', '0 %'],
      ['Tramas que descartó el propio equipo receptor, en todo el ensayo', 'No se sabe', '7'],
      ['Cuánto más tardaron las últimas tramas que las primeras', 'No se sabe', '182 ms'],
    ]);
    expect(rows('held', 'Hacia el reflector', 'Desde el reflector')[0]).toEqual([
      'Tasa objetivo',
      '80 Mbps',
      '50 Mbps',
    ]);
    expect(screen.getByText(/la búsqueda de las tasas no terminó en el tiempo/)).toBeVisible();
    expect(screen.getByText(/los dos comparten algo/)).toBeVisible();
    expect(screen.getByText(/en al menos un 0,14 %/)).toBeVisible();
  });

  it('shows the next result in place of the last one', () => {
    const { rerender } = show(notKept, 'fail');
    const first = rows('asked');

    // The same figures again, as each poll brings them.
    rerender(table(structuredClone(notKept), 'fail'));
    expect(rows('asked')).toEqual(first);

    // Only the direction from the reflector is another one now.
    const down = { asked: rate(60), held: rate(40) };
    rerender(table({ ...notKept, down }, 'fail'));
    expect(rows('asked').map(([, up]) => up)).toEqual(first.map(([, up]) => up));
    expect(rows('asked')[0]).toEqual(['Target rate', '100 Mbps', '60 Mbps']);
    expect(rows('held')[0]).toEqual(['Target rate', '80 Mbps', '40 Mbps']);

    const kept = { asked: rate(100), held: rate(100) };
    rerender(
      table({ up: kept, down: kept, sharedCapacity: false, repeated: 0, noticedPct: 0.13 }, 'pass'),
    );
    expect(screen.queryByTestId('two-way-held')).toBeNull();
    expect(screen.queryByText(/the two share something/)).toBeNull();
  });
});
