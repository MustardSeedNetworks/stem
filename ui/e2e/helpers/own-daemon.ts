import { type ChildProcess, spawn } from 'node:child_process';
import { once } from 'node:events';
import { createWriteStream } from 'node:fs';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { type AddressInfo, createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { type APIRequest, test as base, expect } from '@playwright/test';

/**
 * A claimed daemon one test starts and owns, beside the suite's.
 *
 * Stem has one administrator, so a test that locks the account, changes its
 * password or ends its sessions would do that to every worker on the suite's
 * daemon. This one is the same binary under scripts/e2e-daemon.sh.
 */

const REPO = resolve(import.meta.dirname, '../../..');
const READY_MS = 30_000;

async function freePort(): Promise<number> {
  const server = createServer().listen(0, '127.0.0.1');
  await once(server, 'listening');
  const { port } = server.address() as AddressInfo;
  server.close();
  await once(server, 'close');
  return port;
}

export class OwnDaemon {
  readonly dataDir: string;
  readonly url: string;
  readonly #port: number;
  #process: ChildProcess | null = null;
  readonly #env: Record<string, string>;
  #password = '';

  private constructor(dataDir: string, port: number, env: Record<string, string>) {
    this.dataDir = dataDir;
    this.#port = port;
    this.#env = env;
    this.url = `https://localhost:${port}`;
  }

  static async start(requests: APIRequest, env: Record<string, string> = {}): Promise<OwnDaemon> {
    const dataDir = await mkdtemp(join(tmpdir(), 'stem-e2e-own.'));
    const daemon = new OwnDaemon(dataDir, await freePort(), env);
    try {
      await daemon.#run(requests, []);
      daemon.#password = (await readFile(join(daemon.dataDir, 'admin-password'), 'utf8')).trim();
    } catch (error) {
      await daemon.remove();
      throw error;
    }
    return daemon;
  }

  /** The administrator password the daemon was claimed with. */
  get password(): string {
    return this.#password;
  }

  /** Stops the daemon and starts it again on the same data and port. */
  async restart(requests: APIRequest): Promise<void> {
    await this.#stop();
    // Claimed already, so the script must not run setup again.
    await this.#run(requests, ['unclaimed']);
  }

  async remove(): Promise<void> {
    await this.#stop();
    await rm(this.dataDir, { recursive: true, force: true });
  }

  async #run(requests: APIRequest, claim: string[]): Promise<void> {
    const out = join(this.dataDir, 'daemon.out');
    const log = createWriteStream(out, { flags: 'a' });
    await once(log, 'open');
    const child = spawn(
      join(REPO, 'scripts/e2e-daemon.sh'),
      [this.dataDir, String(this.#port), ...claim],
      // Its own process group, so stop() reaches anything the script left.
      {
        detached: true,
        stdio: ['ignore', log, log],
        env: { ...process.env, ...this.#env },
      },
    );
    this.#process = child;
    const api = await requests.newContext({ baseURL: this.url, ignoreHTTPSErrors: true });
    try {
      await expect
        .poll(
          async () => {
            if (child.exitCode !== null) {
              const tail = (await readFile(out, 'utf8')).slice(-4000);
              throw new Error(`stem exited ${child.exitCode}:\n${tail}`);
            }
            return api.get('/__version').then(
              (r) => r.status(),
              () => 0,
            );
          },
          { message: 'the daemon answers', timeout: READY_MS, intervals: [100, 250] },
        )
        .toBe(200);
    } finally {
      await api.dispose();
    }
  }

  async #stop(): Promise<void> {
    const child = this.#process;
    this.#process = null;
    if (!child?.pid || child.exitCode !== null || child.signalCode !== null) {
      return;
    }
    const exited = once(child, 'exit');
    process.kill(-child.pid, 'SIGTERM');
    await exited;
  }
}

/** `page` signed out, on a daemon this test alone uses. */
export const test = base.extend<{ daemon: OwnDaemon; daemonEnv: Record<string, string> }>({
  /** Added to the environment scripts/e2e-daemon.sh runs under. */
  daemonEnv: [{}, { option: true }],

  daemon: async ({ playwright, daemonEnv }, use) => {
    const daemon = await OwnDaemon.start(playwright.request, daemonEnv);
    try {
      await use(daemon);
    } finally {
      await daemon.remove();
    }
  },

  baseURL: async ({ daemon }, use) => {
    await use(daemon.url);
  },

  storageState: { cookies: [], origins: [] },
});
