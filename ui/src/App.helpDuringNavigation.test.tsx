/**
 * The regression behind #1305: a help click that lands between a navigation
 * and the commit of its page used to open the drawer and lose it again. The
 * page's chunk is held here until the test has looked inside that window. A
 * file of its own, because React.lazy loads a page only once.
 */
import { renderSettled } from '@mustardseednetworks/ui-shared/test/renderSettled';
import { notifyManager, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, screen, within } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import App from './App';
import { getQueryClient } from './lib/queryClient';
import { useAuthStore } from './stores/auth-store';

// React Query hands results over on a zero timer, which act() does not wait for
// and renderSettled cannot see.
notifyManager.setScheduler(queueMicrotask);

const chunk = vi.hoisted(() => {
  let release: () => void = () => {};
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { release, released };
});

vi.mock('./utils/logger', () => ({ logError: vi.fn(), logWarn: vi.fn() }));
vi.mock('./pages/MeasurePage', async (importOriginal) => {
  await chunk.released;
  return importOriginal();
});

beforeAll(async () => {
  await Promise.all([import('./components/HelpDrawer'), import('./pages/BenchmarkPage')]);
}, 60_000);

it('opens help for the destination once its page arrives, not over the page being left', async () => {
  // The sign-in gate's probe finds a session; nothing else is answered.
  const signedIn = ['/api/v1/setup/status', '/api/v1/auth/mfa/status'];
  vi.mocked(global.fetch).mockImplementation(async (input) =>
    signedIn.includes(String(input))
      ? new Response('{"needsSetup":false}', { status: 200 })
      : new Response('{}', { status: 404 }),
  );
  useAuthStore.setState({ isAuthenticated: true });
  localStorage.setItem('stem-role', 'test_master');
  window.history.replaceState(null, '', '/tests/benchmark');
  await renderSettled(
    <QueryClientProvider client={getQueryClient()}>
      <App />
    </QueryClientProvider>,
  );
  const help = screen.getByTestId('page-header-help-button');

  fireEvent.click(
    within(screen.getByTestId('sidebar-desktop')).getByTestId('nav-item-tests/measure'),
  );
  fireEvent.click(help);
  expect(window.location.pathname).toBe('/tests/measure');
  await act(async () => {});
  expect(screen.queryByTestId('help-drawer')).not.toBeInTheDocument();

  chunk.release();
  await act(() => vi.dynamicImportSettled());
  expect(screen.getByTestId('help-drawer')).toHaveTextContent('UDP Probe');
});
