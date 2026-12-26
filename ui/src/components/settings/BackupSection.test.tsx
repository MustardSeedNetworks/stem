/** Settings backup, its restore, the health checks and the support bundle. */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import {
  READINESS_ENDPOINT,
  SETTINGS_BACKUP_ENDPOINT,
  SETTINGS_RESTORE_ENDPOINT,
  SUPPORT_BUNDLE_ENDPOINT,
} from '../../lib/maintenance';
import { STEP_UP_HEADER } from '../../lib/stepUp';
import { useAuthStore } from '../../stores/auth-store';
import { BackupSection } from './BackupSection';
import { HealthSection } from './HealthSection';

const BACKUP = '{"product":"stem","version":1}';

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;
let saved: string[];

function daemon(answers: Record<string, () => Response>): void {
  fetchMock.mockImplementation(async (url: string) => {
    if (url === '/api/v1/auth/csrf-token') return jsonResponse({ token: 'csrf' });
    if (url === '/api/v1/auth/step-up') {
      return jsonResponse({ token: 'step-up', expiresAt: '2026-12-22T10:05:00Z' });
    }
    const answer = answers[url];
    if (!answer) throw new Error(`unexpected request to ${url}`);
    return answer();
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
  saved = [];
  URL.createObjectURL = vi.fn(() => 'blob:stem');
  URL.revokeObjectURL = vi.fn();
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function click(
    this: HTMLAnchorElement,
  ) {
    saved.push(this.download);
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function restoreFile(): Promise<void> {
  const user = userEvent.setup();
  render(<BackupSection />);
  await user.click(screen.getByTestId('restore-open'));
  expect(screen.getByTestId('restore-confirm')).toBeDisabled();
  await user.upload(
    screen.getByTestId('restore-file'),
    new File([BACKUP], 'stem-settings.json', { type: 'application/json' }),
  );
  await user.type(screen.getByTestId('restore-password'), 'a-long-password');
  await user.click(screen.getByTestId('restore-confirm'));
}

describe('BackupSection', () => {
  it('saves the backup under the name the daemon gives it', async () => {
    daemon({
      [SETTINGS_BACKUP_ENDPOINT]: () =>
        jsonResponse({}, 200, {
          'Content-Disposition': 'attachment; filename="stem-settings-20261222-100000.json"',
        }),
    });
    render(<BackupSection />);
    await userEvent.click(screen.getByTestId('backup-download'));
    await waitFor(() => expect(saved).toEqual(['stem-settings-20261222-100000.json']));
  });

  it('restores the file with a step-up and says what did not carry over', async () => {
    daemon({
      [SETTINGS_RESTORE_ENDPOINT]: () =>
        jsonResponse({ status: 'restored', warning: 'The reflector will not start at boot.' }),
    });
    await restoreFile();

    expect(await screen.findByTestId('restore-done')).toHaveTextContent('will not start at boot');
    // Only a reload leads on: the page then reads the role and the settings again.
    await userEvent.keyboard('{Escape}');
    expect(screen.getByTestId('restore-reload')).toBeInTheDocument();
    const sent = fetchMock.mock.calls.find(([url]) => url === SETTINGS_RESTORE_ENDPOINT)?.[1];
    expect(sent.body).toBe(BACKUP);
    expect(new Headers(sent.headers).get(STEP_UP_HEADER)).toBe('step-up');
  });

  it('keeps the dialog and shows why a backup is refused', async () => {
    daemon({
      [SETTINGS_RESTORE_ENDPOINT]: () =>
        jsonResponse({ code: 'conflict', message: 'A test is running.', hint: 'Stop it.' }, 409),
    });
    await restoreFile();

    expect(await screen.findByTestId('restore-error')).toHaveTextContent('A test is running.');
    expect(screen.queryByTestId('restore-reload')).toBeNull();
  });
});

const refused = (): Response =>
  jsonResponse({ code: 'internal', message: 'It could not be read.', hint: 'Try again.' }, 500);

describe('BackupSection when something goes wrong', () => {
  it('says why the backup could not be downloaded', async () => {
    daemon({ [SETTINGS_BACKUP_ENDPOINT]: refused });
    render(<BackupSection />);
    await userEvent.click(screen.getByTestId('backup-download'));
    expect(await screen.findByTestId('backup-error')).toHaveTextContent('It could not be read.');
    expect(saved).toEqual([]);
  });

  it('closes without restoring when cancelled', async () => {
    daemon({});
    render(<BackupSection />);
    await userEvent.click(screen.getByTestId('restore-open'));
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByTestId('restore-dialog')).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('restores on Enter in the password field', async () => {
    daemon({ [SETTINGS_RESTORE_ENDPOINT]: () => jsonResponse({ status: 'restored' }) });
    render(<BackupSection />);
    await userEvent.click(screen.getByTestId('restore-open'));
    await userEvent.upload(
      screen.getByTestId('restore-file'),
      new File([BACKUP], 'stem-settings.json', { type: 'application/json' }),
    );
    await userEvent.type(screen.getByTestId('restore-password'), 'a-long-password{Enter}');
    expect(await screen.findByTestId('restore-done')).toHaveTextContent('Reload Stem to see them');
  });
});

describe('HealthSection', () => {
  it('says why the checks or the bundle could not be read', async () => {
    daemon({ [READINESS_ENDPOINT]: refused, [SUPPORT_BUNDLE_ENDPOINT]: refused });
    render(<HealthSection />);
    expect(await screen.findByTestId('health-error')).toHaveTextContent('It could not be read.');
    await userEvent.click(screen.getByTestId('support-bundle-download'));
    expect(await screen.findByTestId('health-error')).toHaveTextContent('It could not be read.');
    expect(saved).toEqual([]);
  });

  it('shows each check, a failed one with its reason, from a 503', async () => {
    daemon({
      [READINESS_ENDPOINT]: () =>
        jsonResponse(
          {
            status: 'not_ready',
            checks: {
              auth: { status: 'error', error: 'not initialized' },
              server: { status: 'ok' },
              reflector: { status: 'error', error: 'reflector.json cannot be read' },
            },
          },
          503,
        ),
    });
    render(<HealthSection />);

    expect(await screen.findByTestId('health-auth')).toHaveTextContent('Failed');
    expect(screen.getByTestId('health-auth')).toHaveTextContent('not initialized');
    expect(screen.getByTestId('health-server')).toHaveTextContent('OK');
    expect(screen.getByTestId('health-reflector')).toHaveTextContent('Reflector settings');
  });

  it('downloads the support bundle', async () => {
    daemon({
      [READINESS_ENDPOINT]: () => jsonResponse({ status: 'ready', checks: {} }),
      [SUPPORT_BUNDLE_ENDPOINT]: () => new Response('bundle'),
    });
    render(<HealthSection />);
    await userEvent.click(screen.getByTestId('support-bundle-download'));
    await waitFor(() => expect(saved).toEqual(['stem-support.tar.gz']));
  });
});
