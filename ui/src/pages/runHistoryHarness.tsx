import { QueryClientProvider } from '@tanstack/react-query';
import { type RenderResult, render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { createQueryClient } from '../lib/queryClient';
import type { LeftOut } from '../lib/runHistory';
import type { TestResult } from '../types/api';
import type { StoredRun } from '../types/generated/stored-run';

export type StoredRecord = StoredRun & { result?: TestResult };

/** A stored run with the fields the daemon always sends. */
export function storedRun(
  run: Partial<StoredRecord> & Pick<StoredRun, 'id' | 'testType'>,
): StoredRecord {
  return {
    module: 'benchmark',
    status: 'completed',
    startedAt: '2026-08-17T09:00:00Z',
    completedAt: '2026-08-17T10:00:00Z',
    duration: 1000,
    stemVersion: '0.55.0',
    stemCommit: 'abcdef0',
    ...run,
  };
}

export const RUN_LIMIT = 500;

/** The daemon's /api/v1/runs over `runs`, which a test may change or make fail. */
export class FakeRunHistory {
  runs: StoredRecord[];
  failure: { status: number; message: string } | null = null;
  leftOut?: LeftOut;

  constructor(runs: StoredRecord[]) {
    this.runs = runs;
  }

  fetch(input: string, init?: RequestInit): Promise<Response> {
    if (this.failure) {
      const { status, message } = this.failure;
      return Promise.resolve(Response.json({ code: 'internal', message }, { status }));
    }
    const url = new URL(input, 'https://stem.test');
    const id = decodeURIComponent(url.pathname.replace(/^\/api\/v1\/runs\/?/, ''));
    if (init?.method === 'DELETE') {
      this.runs = id ? this.runs.filter((run) => run.id !== id) : [];
      return Promise.resolve(new Response(null, { status: 204 }));
    }
    if (id) {
      return Promise.resolve(Response.json(this.runs.find((run) => run.id === id)));
    }
    const withResults = url.searchParams.get('results') === 'true';
    const runs = withResults ? this.runs : this.runs.map(({ result: _result, ...run }) => run);
    return Promise.resolve(Response.json({ runs, limit: RUN_LIMIT, leftOut: this.leftOut }));
  }
}

export function renderWithQueries(ui: ReactElement): RenderResult {
  const client = createQueryClient();
  client.setDefaultOptions({ queries: { retry: false } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}
