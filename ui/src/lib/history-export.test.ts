import { describe, expect, it } from 'vitest';
import type { PacketPath } from '../types/generated/test-result';
import { exportFileName, historyToCsv, historyToJson } from './history-export';
import type { HistoricalResult } from './runHistory';

const build = { stemVersion: '0.55.0', stemCommit: 'abcdef0' };
/** When a run ended, and the cells those stamps become. */
const stamps = {
  ...build,
  startedAt: '2026-08-17T11:00:00Z',
  completedAt: '2026-08-17T11:00:05Z',
  duration: 5000,
};
const stampCells = '2026-08-17T11:00:00Z,2026-08-17T11:00:05Z,5000,,,,';

const passed: HistoricalResult = {
  ...build,
  id: '2026-08-17T10:00:00Z-RFC 2544',
  testType: 'RFC 2544',
  module: 'benchmark',
  status: 'completed',
  startedAt: '2026-08-17T09:58:00Z',
  completedAt: '2026-08-17T10:00:00Z',
  duration: 120000,
  linkSpeed: { mbps: 1000, source: 'entered', portMbps: 2500 },
  verdict: 'pass',
  metrics: { throughput_mbps: 940, frame_size: 1518 },
};

const failed: HistoricalResult = {
  ...stamps,
  id: '2026-08-17T11:00:00Z-Y.1564',
  testType: 'Y.1564',
  module: 'servicetest',
  status: 'error',
  verdict: 'fail',
  error: 'peer unreachable, "no reply"',
  metrics: { loss_pct: '-0.5', latency_us: -1 },
};

const noVerdict: HistoricalResult = {
  ...stamps,
  id: 'no-verdict',
  testType: 'Traffic',
  module: 'trafficgen',
  status: 'stopped',
};

function path(taken: Partial<PacketPath>): PacketPath {
  return {
    path: 'none',
    xdpAttach: null,
    zeroCopy: false,
    inKernelReflect: false,
    queues: 1,
    realtime: true,
    fallbackReason: null,
    detail: '',
    ...taken,
  };
}

function parse(csv: string): string[] {
  expect(csv.endsWith('\r\n')).toBe(true);
  return csv.slice(0, -2).split('\r\n');
}

describe('historyToCsv', () => {
  it('writes a header plus one row per run, metrics as sorted union columns', () => {
    const lines = parse(historyToCsv([passed, failed, noVerdict]));

    expect(lines).toEqual([
      'id,testType,module,status,verdict,startedAt,completedAt,durationMs,linkSpeedMbps,linkSpeedSource,linkSpeedPortMbps,packetPath,error,frame_size,latency_us,loss_pct,throughput_mbps',
      '2026-08-17T10:00:00Z-RFC 2544,RFC 2544,benchmark,completed,PASS,2026-08-17T09:58:00Z,2026-08-17T10:00:00Z,120000,1000,entered,2500,,,1518,,,940',
      `2026-08-17T11:00:00Z-Y.1564,Y.1564,servicetest,error,FAIL,${stampCells},"peer unreachable, ""no reply""",,-1,-0.5,`,
      `no-verdict,Traffic,trafficgen,stopped,,${stampCells},,,,,`,
    ]);
  });

  it('leaves the verdict empty for a run that recorded none, never PASS', () => {
    const [, row] = parse(historyToCsv([noVerdict]));

    expect(row.split(',')[4]).toBe('');
  });

  it.each([
    ['pass', 'PASS'],
    ['fail', 'FAIL'],
    ['inconclusive', 'INCONCLUSIVE'],
    ['error', 'ERROR'],
  ] as const)('writes the verdict %s as %s', (verdict, cell) => {
    const [, row] = parse(historyToCsv([{ ...passed, verdict }]));

    expect(row.split(',')[4]).toBe(cell);
  });

  it('writes a row per test of a run, with its verdict, limits and measurements', () => {
    const run: HistoricalResult = {
      ...stamps,
      id: 'run-1',
      testType: 'tsn_latency, udp_probe',
      module: 'certify, measure',
      status: 'error',
      verdict: 'fail',
      steps: [
        {
          testType: 'tsn_latency',
          module: 'certify',
          status: 'failed',
          verdict: 'fail',
          reason: 'too slow',
          criteria: { maxLatencyNs: 1000 },
          metrics: { latencyMaxNs: 2000, 'limits.maxLatency.state': 'notMet' },
        },
        {
          testType: 'udp_probe',
          module: 'measure',
          status: 'passed',
          verdict: 'pass',
          packetPath: path({ path: 'xdp', xdpAttach: 'native', zeroCopy: true }),
        },
        {
          testType: 'udp_probe',
          module: 'measure',
          status: 'passed',
          verdict: 'pass',
          packetPath: path({ path: 'af_packet', fallbackReason: 'setup_failed' }),
        },
        { testType: 'udp_probe', module: 'measure', status: 'skipped' },
      ],
    };

    expect(parse(historyToCsv([run]))).toEqual([
      'id,testType,module,status,verdict,startedAt,completedAt,durationMs,linkSpeedMbps,linkSpeedSource,linkSpeedPortMbps,packetPath,error,criteria.maxLatencyNs,latencyMaxNs,limits.maxLatency.state',
      `run-1,tsn_latency,certify,failed,FAIL,${stampCells},too slow,1000,2000,notMet`,
      `run-1,udp_probe,measure,passed,PASS,${stampCells.slice(0, -1)},xdp native zero-copy,,,,`,
      `run-1,udp_probe,measure,passed,PASS,${stampCells.slice(0, -1)},af_packet,,,,`,
      `run-1,udp_probe,measure,skipped,,${stampCells},,,,`,
    ]);
  });

  it('keeps a formula-shaped string as text but a negative number as a number', () => {
    const lines = parse(
      historyToCsv([
        { ...noVerdict, error: '=HYPERLINK("http://x")', metrics: { note: '@SUM(A1)', d: '-3' } },
      ]),
    );

    expect(lines[0]).toBe(
      'id,testType,module,status,verdict,startedAt,completedAt,durationMs,linkSpeedMbps,linkSpeedSource,linkSpeedPortMbps,packetPath,error,d,note',
    );
    expect(lines[1]).toBe(
      `no-verdict,Traffic,trafficgen,stopped,,${stampCells},"'=HYPERLINK(""http://x"")",-3,'@SUM(A1)`,
    );
  });

  it('quotes a cell that carries a line break', () => {
    const csv = historyToCsv([{ ...noVerdict, error: 'line one\nline two' }]);

    expect(csv).toContain(',"line one\nline two"\r\n');
  });

  it('writes only the header when there is no history', () => {
    expect(parse(historyToCsv([]))).toEqual([
      'id,testType,module,status,verdict,startedAt,completedAt,durationMs,linkSpeedMbps,linkSpeedSource,linkSpeedPortMbps,packetPath,error',
    ]);
  });
});

describe('historyToJson', () => {
  it('round-trips the stored records unchanged', () => {
    expect(JSON.parse(historyToJson([passed, failed, noVerdict]))).toEqual([
      passed,
      failed,
      noVerdict,
    ]);
  });
});

describe('exportFileName', () => {
  it('stamps the local date and time with zero padding', () => {
    expect(exportFileName(new Date(2026, 0, 5, 7, 8, 9), 'csv')).toBe(
      'stem-history-20260105-070809.csv',
    );
  });
});
