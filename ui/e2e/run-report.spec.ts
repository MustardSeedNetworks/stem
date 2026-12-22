import { readFile } from 'node:fs/promises';
import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { PRO_FEATURES, stubLicence } from './helpers/license';
import { storedRun, stubRunHistory } from './helpers/run-history';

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
