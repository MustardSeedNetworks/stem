import { readFile } from 'node:fs/promises';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { NO_BENCH, NO_BENCH_REASON, runSteps, startOnBench } from './helpers/bench';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { pdfText } from './helpers/pdf';
import { useRole } from './helpers/role';
import { storedRun, stubRunHistory } from './helpers/run-history';
import { testCheckbox } from './helpers/settings';

/** A run's PDF report, from the Results page to the saved file (RPT-3). */
test('creates a report of the selected run and remembers the paper size', async ({ page }) => {
  await skipSetupWizard(page);
  await stubRunHistory(page, [
    storedRun({ id: 'stem-0a-1', testType: 'rfc2544_throughput', verdict: 'pass' }),
  ]);
  await stubLicence(page, PRO_FEATURES);
  let asked: unknown;
  await page.route('**/api/v1/runs/stem-0a-1/report', async (route) => {
    asked = route.request().postDataJSON();
    await route.fulfill({
      body: '%PDF-1.7',
      headers: {
        'Content-Type': 'application/pdf',
        'Content-Disposition': 'attachment; filename="stem-report-20260817-100000.pdf"',
      },
    });
  });

  await page.goto('/results');
  await page.getByTestId('history-create-report').click();
  await expect(page.getByTestId('run-report-paper')).toHaveValue('letter');
  await page.getByTestId('run-report-paper').selectOption('a4');
  await page.getByTestId('run-report-customer').fill('Example Clinic');
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByTestId('run-report-create').click(),
  ]);

  expect(download.suggestedFilename()).toBe('stem-report-20260817-100000.pdf');
  expect(await readFile(await download.path(), 'utf8')).toBe('%PDF-1.7');
  expect(asked).toEqual({ language: 'en', paper: 'a4', customer: 'Example Clinic' });
  await expect(page.getByTestId('run-report-dialog')).toBeHidden();

  await page.getByTestId('history-create-report').click();
  await expect(page.getByTestId('run-report-paper')).toHaveValue('a4');
  await expect(page.getByTestId('run-report-customer')).toHaveValue('');
});

/**
 * The whole path on the bench: two real runs, and the signed report of the
 * older one, which is not the one the page opens on.
 */
test.describe('a report of a real run', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test('is the report of the run that was picked', async ({ page }) => {
    test.setTimeout(120_000);
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
    const runs: string[] = [];
    for (const _ of ['older', 'newer']) {
      await page.goto('/tests/measure');
      await testCheckbox(page, 'udp_probe').check();
      await page.getByTestId('probe-config-form').getByLabel('Frames to Send').fill('10');
      const id = await startOnBench(page);
      await runSteps(page, id, 30_000);
      runs.push(id);
    }
    const [older = '', newer = ''] = runs;

    await page.goto('/results');
    await page
      .getByTestId('history-table')
      .getByRole('row', { name: /udp_probe/ })
      .nth(1)
      .click();
    await page.getByTestId('history-create-report').click();
    await expect(page.getByTestId('run-report-subject')).toContainText('udp_probe');
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByTestId('run-report-create').click(),
    ]);

    const text = pdfText(await readFile(await download.path()));
    expect(text).toContain('Network test report');
    expect(text).toContain(older);
    expect(text).not.toContain(newer);
  });
});
