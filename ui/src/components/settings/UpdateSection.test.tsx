/**
 * UpdateSection.test.tsx — the automatic update toggle speaks the daemon's
 * contract: GET on open, POST `{automatic}` with the CSRF header, and the
 * switch shows what the daemon saved rather than what was clicked.
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { useAuthStore } from '../../stores/auth-store';
import { ToastProvider } from '../ui/Toast';
import { UPDATE_SETTINGS_ENDPOINT, UpdateSection } from './UpdateSection';

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';
const CSRF_TOKEN = 'test-csrf-token';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;

function respondWith(post: () => Response): void {
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    if (url === CSRF_ENDPOINT) {
      return jsonResponse({ token: CSRF_TOKEN });
    }
    if (url === UPDATE_SETTINGS_ENDPOINT && init?.method === 'POST') {
      return post();
    }
    return jsonResponse({ automatic: false, source: '/srv/stem-mirror' });
  });
}

function postInit(): RequestInit {
  const call = fetchMock.mock.calls.find(
    ([url, init]) => url === UPDATE_SETTINGS_ENDPOINT && init?.method === 'POST',
  );
  if (call === undefined) {
    throw new Error('no POST to the update settings');
  }
  return call[1] as RequestInit;
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
  fetchMock = vi.fn();
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock as unknown as typeof fetch);
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('UpdateSection', () => {
  it('shows the saved opt-in and its source', async () => {
    respondWith(() => jsonResponse({}));
    render(
      <ToastProvider>
        <UpdateSection />
      </ToastProvider>,
    );

    const toggle = await screen.findByRole('switch', { name: 'Automatic updates' });
    expect(toggle).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByTestId('settings-update-source')).toHaveTextContent('/srv/stem-mirror');
  });

  it('turns it on with {automatic: true} and the CSRF header', async () => {
    respondWith(() => jsonResponse({ automatic: true, source: '/srv/stem-mirror' }));
    render(
      <ToastProvider>
        <UpdateSection />
      </ToastProvider>,
    );
    const toggle = await screen.findByRole('switch', { name: 'Automatic updates' });

    await userEvent.click(toggle);

    await waitFor(() => {
      expect(toggle).toHaveAttribute('aria-checked', 'true');
    });
    const init = postInit();
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBe(CSRF_TOKEN);
    expect(JSON.parse(String(init.body))).toEqual({ automatic: true });
  });

  it('keeps the saved state and says so when the daemon refuses', async () => {
    respondWith(() =>
      jsonResponse(
        {
          code: 'unavailable',
          message: 'The update setting could not be saved.',
          hint: 'Check that the data directory is writable, then try again.',
          requestId: 'req-upd-1',
        },
        503,
      ),
    );
    render(<UpdateSection />);
    const toggle = await screen.findByRole('switch', { name: 'Automatic updates' });

    await userEvent.click(toggle);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'The update setting could not be saved.',
    );
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('data directory');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-upd-1');
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect(toggle).toHaveAttribute('aria-checked', 'false');
  });

  it('says why the setting could not be loaded, with the next step and request id', async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(
        {
          code: 'unavailable',
          message: 'The update setting could not be read.',
          hint: 'Check the service log.',
          requestId: 'req-load-1',
        },
        503,
      ),
    );
    render(<UpdateSection />);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'The update setting could not be read.',
    );
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('service log');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-load-1');
  });

  it('says the service is unreachable when the request never arrives', async () => {
    fetchMock.mockRejectedValue(new TypeError('Failed to fetch'));
    render(<UpdateSection />);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'Could not reach the server.',
    );
  });
});
