/** The signed PDF report of a stored run (POST /api/v1/runs/{id}/report). */
import type { RunReportRequest } from '../types/generated/run-report-request';
import { downloadFile } from './maintenance';
import { safeStorage } from './storage';

/** The Pro feature a report is sold as. */
export const REPORTS_FEATURE = 'reports';

/** The longest job detail the daemon takes. */
export const MAX_JOB_DETAIL = 100;

export type Paper = RunReportRequest['paper'];

const PAPER_KEY = 'stem-report-paper';

/** The paper size chosen last in this browser; Letter until one is. */
export function rememberedPaper(): Paper {
  return safeStorage.getItem(PAPER_KEY) === 'a4' ? 'a4' : 'letter';
}

export function rememberPaper(paper: Paper): void {
  safeStorage.setItem(PAPER_KEY, paper);
}

/** Has the daemon make the report that endpoint answers, and saves it. */
export function downloadReport(endpoint: string, request: RunReportRequest): Promise<void> {
  return downloadFile(endpoint, 'stem-report.pdf', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  });
}
