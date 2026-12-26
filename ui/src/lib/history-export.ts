/**
 * History export
 *
 * Stored runs as a file to hand to someone. CSV is for a spreadsheet: one row per test, its
 * run's summary fields, then one column per limit and per metric any test
 * recorded. The tests of one run share its id. JSON is
 * the stored records as they are.
 */

import type { PacketPath } from '../types/generated/test-result';
import type { HistoricalResult, Metrics } from './runHistory';

const SUMMARY_COLUMNS = [
  'id',
  'testType',
  'module',
  'status',
  'verdict',
  'startedAt',
  'completedAt',
  'durationMs',
  'linkSpeedMbps',
  'linkSpeedSource',
  'linkSpeedPortMbps',
  'packetPath',
  'error',
] as const;

/**
 * PASS, FAIL, INCONCLUSIVE, ERROR or NOT JUDGED. A run with no recorded verdict exports an
 * empty cell, not PASS — the same rule the History page applies on screen.
 */
function verdictOf(result: Row): string {
  return result.verdict === 'notJudged' ? 'NOT JUDGED' : (result.verdict?.toUpperCase() ?? '');
}

/**
 * A spreadsheet runs a cell that starts with `=`, `+`, `-` or `@` as a
 * formula, and the error text and metric strings are daemon data. A leading
 * quote keeps them text (OWASP CSV injection). A string that is just a
 * number, such as "-3.5", is left alone so it still sorts as one.
 */
function neutralize(value: string): string {
  if (!/^[=+\-@\t\r]/.test(value)) {
    return value;
  }
  return value.trim() !== '' && Number.isFinite(Number(value)) ? value : `'${value}`;
}

type Row = Omit<HistoricalResult, 'steps'> & { packetPath?: PacketPath };

/**
 * A row per test of the run. A limit is a column beside the measurements,
 * marked `criteria.` as `stem test --csv` marks it. A run stored without its
 * tests is one row.
 */
function rowsOf({ steps, ...run }: HistoricalResult): Row[] {
  if (!steps?.length) {
    return [run];
  }
  return steps.map((step) => ({
    ...run,
    testType: step.testType,
    module: step.module,
    status: step.status,
    verdict: step.verdict,
    error: step.reason,
    packetPath: step.packetPath,
    metrics: { ...limitsOf(step.criteria), ...step.metrics },
  }));
}

function limitsOf(criteria: Record<string, number> = {}): Metrics {
  return Object.fromEntries(
    Object.entries(criteria).map(([name, limit]) => [`criteria.${name}`, limit]),
  );
}

/** RFC 4180 quoting: a cell with a comma, quote or line break is quoted. */
function cell(value: string | number | boolean | undefined): string {
  if (value === undefined) {
    return '';
  }
  const text = typeof value === 'string' ? neutralize(value) : String(value);
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text;
}

/** Such as `xdp native zero-copy`, so that a sheet can group the tests that compare. */
function pathOf(path: PacketPath | undefined): string | undefined {
  if (path?.path !== 'xdp') {
    return path?.path;
  }
  return ['xdp', path.xdpAttach, path.zeroCopy ? 'zero-copy' : 'copy'].filter(Boolean).join(' ');
}

export function historyToCsv(results: readonly HistoricalResult[]): string {
  const tests = results.flatMap(rowsOf);
  const metricColumns = [...new Set(tests.flatMap((r) => Object.keys(r.metrics ?? {})))].sort();
  const rows = tests.map((r) =>
    [
      r.id,
      r.testType,
      r.module,
      r.status,
      verdictOf(r),
      r.startedAt,
      r.completedAt,
      r.duration,
      r.linkSpeed?.mbps,
      r.linkSpeed?.source,
      r.linkSpeed?.portMbps,
      pathOf(r.packetPath),
      r.error,
      ...metricColumns.map((key) => r.metrics?.[key]),
    ]
      .map(cell)
      .join(','),
  );
  return [[...SUMMARY_COLUMNS, ...metricColumns].map(cell).join(','), ...rows]
    .map((line) => `${line}\r\n`)
    .join('');
}

export function historyToJson(results: readonly HistoricalResult[]): string {
  return `${JSON.stringify(results, null, 2)}\n`;
}

/** `stem-history-20260925-081700.csv`, in the operator's local time. */
export function exportFileName(now: Date, extension: 'csv' | 'json'): string {
  const pad = (n: number): string => String(n).padStart(2, '0');
  const date = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}`;
  const time = `${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
  return `stem-history-${date}-${time}.${extension}`;
}

export function downloadFile(fileName: string, mimeType: string, content: string): void {
  const url = URL.createObjectURL(new Blob([content], { type: mimeType }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
}
