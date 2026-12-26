import { readFile } from 'node:fs/promises';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { storedRun, stubRunHistory } from './helpers/run-history';

/**
 * History export (#1262, plan row UI-STEM-6): the file an operator gets from
 * the runs the daemon has kept.
 */

const stored = [
  storedRun({
    id: 'stem-0a-2',
    testType: 'Y.1564',
    module: 'servicetest',
    status: 'error',
    startedAt: '2026-08-17T10:59:00Z',
    completedAt: '2026-08-17T11:00:00Z',
    duration: 60000,
    verdict: 'fail',
    error: 'peer unreachable',
  }),
  storedRun({
    id: 'stem-0a-1',
    testType: 'RFC 2544',
    verdict: 'pass',
    result: { status: 'completed', data: { throughput_mbps: 940 } },
  }),
];

test.describe('History export', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await stubRunHistory(page, [...stored]);
    await page.goto('/results');
    await expect(
      page.getByTestId('history-table').getByRole('row', { name: /Y\.1564/ }),
    ).toBeVisible();
  });

  test('exports one CSV row per stored run with its summary fields', async ({ page }) => {
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByTestId('history-export-csv').click(),
    ]);

    expect(download.suggestedFilename()).toMatch(/^stem-history-\d{8}-\d{6}\.csv$/);
    const csv = await readFile(await download.path(), 'utf8');
    expect(csv.trimEnd().split('\r\n')).toEqual([
      'id,testType,module,status,verdict,startedAt,completedAt,durationMs,linkSpeedMbps,linkSpeedSource,linkSpeedPortMbps,packetPath,error,throughput_mbps',
      'stem-0a-2,Y.1564,servicetest,error,FAIL,2026-08-17T10:59:00Z,2026-08-17T11:00:00Z,60000,,,,,peer unreachable,',
      'stem-0a-1,RFC 2544,benchmark,completed,PASS,2026-08-17T09:58:00Z,2026-08-17T10:00:00Z,120000,,,,,,940',
    ]);
  });

  test('exports the stored runs as JSON', async ({ page }) => {
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByTestId('history-export-json').click(),
    ]);

    expect(download.suggestedFilename()).toMatch(/^stem-history-\d{8}-\d{6}\.json$/);
    expect(JSON.parse(await readFile(await download.path(), 'utf8'))).toMatchObject([
      { id: 'stem-0a-2', error: 'peer unreachable' },
      { id: 'stem-0a-1', metrics: { throughput_mbps: 940 } },
    ]);
  });
});
