import { type ChildProcess, spawn } from 'node:child_process';
import { once } from 'node:events';
import { createWriteStream } from 'node:fs';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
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

/**
 * Below the ports that Linux (32768) and macOS (49152) give to outgoing connections, which
 * could take one before Stem does, and above those of scripts/run-e2e.sh. Each worker has
 * its own.
 */
const FIRST_PORT = 20_000;
const PORTS_PER_WORKER = 100;
let started = 0;

function nextPort(): number {
  const port = FIRST_PORT + base.info().parallelIndex * PORTS_PER_WORKER;
  return port + (started++ % PORTS_PER_WORKER);
}

class PortTaken extends Error {}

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
    const daemon = await OwnDaemon.#startOnFreePort(requests, env, []);
    daemon.#password = (await readFile(join(daemon.dataDir, 'admin-password'), 'utf8')).trim();
    return daemon;
  }

  /** One whose administrator the test creates. */
  static startUnclaimed(requests: APIRequest): Promise<OwnDaemon> {
    return OwnDaemon.#startOnFreePort(requests, {}, ['unclaimed']);
  }

  /** Another program can have the port. The next one is tried once; every other failure stands. */
  static async #startOnFreePort(
    requests: APIRequest,
    env: Record<string, string>,
    claim: string[],
  ): Promise<OwnDaemon> {
    try {
      return await OwnDaemon.#startOn(nextPort(), requests, env, claim);
    } catch (error) {
      if (!(error instanceof PortTaken)) throw error;
      return await OwnDaemon.#startOn(nextPort(), requests, env, claim);
    }
  }

  static async #startOn(
    port: number,
    requests: APIRequest,
    env: Record<string, string>,
    claim: string[],
  ): Promise<OwnDaemon> {
    const daemon = new OwnDaemon(await mkdtemp(join(tmpdir(), 'stem-e2e-own.')), port, env);
    try {
      await daemon.#run(requests, claim);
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
    // A restart writes behind what the daemon wrote before it.
    const before = (await readFile(out, 'utf8')).length;
    const output = async () => (await readFile(out, 'utf8')).slice(before);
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
      // Only once this daemon listens: before that, another one on the port could answer.
      await expect
        .poll(
          async () =>
            child.exitCode !== null ||
            ((await output()).includes('Starting HTTPS server') &&
              (await api.get('/__version').then(
                (r) => r.ok(),
                () => false,
              ))),
          { message: 'the daemon answers', timeout: READY_MS, intervals: [100, 250] },
        )
        .toBe(true);
    } finally {
      await api.dispose();
    }
    if (child.exitCode !== null) {
      const why = `stem exited ${child.exitCode}:\n${(await output()).slice(-4000)}`;
      throw why.includes('address already in use') ? new PortTaken(why) : new Error(why);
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
