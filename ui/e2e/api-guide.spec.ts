import { execFile } from 'node:child_process';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { promisify } from 'node:util';
import { expect } from '@playwright/test';
import { test } from './fixtures';
import { TEST_CREDENTIALS } from './helpers/auth';
import { BENCH, NO_BENCH, NO_BENCH_REASON } from './helpers/bench';
import { rail } from './helpers/rail';
import { openSettingsTab } from './helpers/settings';

const GUIDE = resolve('../docs/API_GUIDE.md');
const MARKER = '<!-- ui/e2e/api-guide.spec.ts runs the next block as it stands. -->';
const run = promisify(execFile);

/** The guide's script, as a reader copies it. */
async function guideScript(): Promise<string> {
  const [, after] = (await readFile(GUIDE, 'utf8')).split(MARKER);
  const script = after?.match(/```sh\n([\s\S]*?)```/)?.[1];
  if (script === undefined) throw new Error(`no script after the marker in ${GUIDE}`);
  return script;
}

test.describe('The API guide', () => {
  test.skip(NO_BENCH, NO_BENCH_REASON);

  test('its script runs a test and reads the result', async ({ page, baseURL }) => {
    test.setTimeout(120_000);
    await page.goto('/results');
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Account');
    await page.getByTestId('token-create').click();
    await page.getByTestId('token-name').fill('guide');
    await page.getByTestId('token-scope-run').check();
    await page.getByTestId('token-password').fill(TEST_CREDENTIALS.password);
    await page.getByTestId('create-token-confirm').click();
    const secret = ((await page.getByTestId('token-secret').textContent()) ?? '').trim();
    expect(secret).toMatch(/^stem_pat_/);

    const dir = await mkdtemp(join(tmpdir(), 'stem-api-guide-'));
    try {
      const certificate = await page.request.get('/api/v1/certificate?format=crt');
      expect(certificate.status()).toBe(200);
      await writeFile(join(dir, 'stem.crt'), await certificate.body());
      await writeFile(join(dir, 'stem-token'), `Authorization: Bearer ${secret}\n`, {
        mode: 0o600,
      });
      await writeFile(join(dir, 'throughput.sh'), await guideScript());

      const { stdout } = await run('sh', ['throughput.sh'], {
        cwd: dir,
        env: {
          ...process.env,
          STEM: baseURL ?? '',
          INTERFACE: BENCH.iface,
          PEER: BENCH.peer,
        },
      });
      const printed = JSON.parse(stdout) as { status: string; verdict: string; result: unknown };
      expect(printed).toMatchObject({ status: 'completed', verdict: 'pass' });
      expect(printed.result).toBeTruthy();
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });
});
