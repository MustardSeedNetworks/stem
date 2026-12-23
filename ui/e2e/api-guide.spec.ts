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
const execute = promisify(execFile);

/** What a script printed, and whether it exited with 0. */
async function run(
  script: string,
  cwd: string,
  env: Record<string, string>,
): Promise<{ stdout: string; stderr: string; ok: boolean }> {
  try {
    const { stdout, stderr } = await execute('sh', [script], {
      cwd,
      env: { ...process.env, ...env },
    });
    return { stdout, stderr, ok: true };
  } catch (error) {
    const { stdout, stderr } = error as { stdout: string; stderr: string };
    return { stdout, stderr, ok: false };
  }
}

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
    // A name of its own, so that the test can run again on the same daemon.
    await page.getByTestId('token-name').fill(`guide ${Date.now()}`);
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

      const { stdout, stderr, ok } = await run('throughput.sh', dir, {
        STEM: baseURL ?? '',
        INTERFACE: BENCH.iface,
        PEER: BENCH.peer,
      });
      expect(stdout, `the script printed no result: ${stderr}`).toMatch(/^\{/);
      const printed = JSON.parse(stdout) as { status: string; verdict: string; result: unknown };
      expect(printed.status).toBe('completed');
      expect(printed.result).toBeTruthy();
      // A busy runner cannot always drive the link to its limit. The run is then
      // inconclusive, and the script may only call a pass a pass.
      expect(['pass', 'inconclusive'], stdout).toContain(printed.verdict);
      expect(ok).toBe(printed.verdict === 'pass');
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });
});
