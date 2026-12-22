import type { Page } from '@playwright/test';

/**
 * A stored run as GET /api/v1/runs/{id} answers it. A terminal run needs a
 * dataplane or a licence the suite's daemon deliberately lacks (see
 * `history-run.spec.ts`), so the specs about the Results page answer the run
 * history themselves.
 */
export interface StoredRun {
  id: string;
  testType: string;
  module: string;
  status: string;
  verdict?: string;
  error?: string;
  startedAt: string;
  completedAt: string;
  duration: number;
  stemVersion: string;
  stemCommit: string;
  result: { status: string; data?: Record<string, unknown> };
}

export function storedRun(run: Pick<StoredRun, 'id' | 'testType'> & Partial<StoredRun>): StoredRun {
  return {
    module: 'benchmark',
    status: 'completed',
    startedAt: '2026-08-17T09:58:00Z',
    completedAt: '2026-08-17T10:00:00Z',
    duration: 120000,
    stemVersion: '0.55.0',
    stemCommit: 'abcdef0',
    result: { status: 'completed' },
    ...run,
  };
}

/** Answers the run history from `runs`, newest first, deletions included. */
export async function stubRunHistory(page: Page, runs: StoredRun[]): Promise<StoredRun[]> {
  await page.route('**/api/v1/runs**', async (route) => {
    const { pathname, searchParams } = new URL(route.request().url());
    const id = decodeURIComponent(pathname.replace(/^\/api\/v1\/runs\/?/, ''));
    if (route.request().method() === 'DELETE') {
      runs.splice(0, runs.length, ...(id ? runs.filter((run) => run.id !== id) : []));
      await route.fulfill({ status: 204 });
    } else if (id) {
      await route.fulfill({ json: runs.find((run) => run.id === id) });
    } else {
      const full = searchParams.get('results') === 'true';
      await route.fulfill({
        json: { runs: full ? runs : runs.map(({ result: _, ...run }) => run), limit: 500 },
      });
    }
  });
  return runs;
}
