/**
 * App.test.tsx — the signed-in app as one piece: every route inside the real
 * shell, with only the daemon's answers stood in for.
 */
import { renderSettled } from '@mustardseednetworks/ui-shared/test/renderSettled';
import { notifyManager, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import i18n from './i18n';
import { getQueryClient } from './lib/queryClient';
import { useAuthStore } from './stores/auth-store';
import { useShellStore } from './stores/shell-store';

vi.mock('./utils/logger', () => ({ logError: vi.fn(), logWarn: vi.fn() }));

// React Query hands results over on a zero timer, which act() does not wait for
// and renderSettled cannot see.
notifyManager.setScheduler(queueMicrotask);

type Answer = () => Promise<Response>;

const json =
  (body: unknown, status = 200): Answer =>
  async () =>
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    });

const INTERFACE = {
  name: 'eth-test0',
  mac: '02:00:00:00:00:01',
  isUp: true,
  isPhysical: true,
  speed: 1000,
  score: 100,
};

/** The sign-in gate's probe finds a session: the shell renders only behind one. */
const SIGNED_IN: Record<string, Answer> = {
  '/api/v1/setup/status': json({ needsSetup: false }),
  '/api/v1/auth/mfa/status': json({ totpEnabled: false }),
};

/** What a healthy, idle daemon answers; anything else is a 404. */
const HEALTHY: Record<string, Answer> = {
  '/api/v1/interfaces': json([INTERFACE]),
  '/api/v1/stats': json({ uptime: 5, testStatus: 'idle' }),
};

function daemonAnswers(
  answers: Record<string, Answer>,
  otherwise: Answer = json({ message: 'not found' }, 404),
): void {
  vi.mocked(global.fetch).mockImplementation((input) => {
    const url = input instanceof Request ? input.url : String(input);
    const { pathname } = new URL(url, window.location.origin);
    return (SIGNED_IN[pathname] ?? answers[pathname] ?? otherwise)();
  });
}

/** Every request past the sign-in gate gets the same answer. */
function everyCall(answer: Answer): void {
  daemonAnswers({}, answer);
}

async function open(path: string, role: 'reflector' | 'test_master' = 'test_master') {
  localStorage.setItem('stem-role', role);
  window.history.replaceState(null, '', path);
  await renderSettled(
    <QueryClientProvider client={getQueryClient()}>
      <App />
    </QueryClientProvider>,
  );
  return screen.getByTestId('page-header-title');
}

const rail = () => within(screen.getByTestId('sidebar-desktop'));

const TEST_ROUTES = [
  '/tests/benchmark',
  '/tests/servicetest',
  '/tests/trafficgen',
  '/tests/measure',
  '/tests/certify',
];
const OTHER_ROUTES = ['/reflector', '/devices', '/campaigns', '/results'];

// Loaded up front, so no test waits on a lazy import's first transform.
beforeAll(async () => {
  await Promise.all([
    import('./components/HelpDrawer'),
    import('./components/SettingsDrawer'),
    import('./components/ui/CommandPalette'),
    import('./pages/BenchmarkPage'),
    import('./pages/CertifyPage'),
    import('./pages/HistoryPage'),
    import('./pages/MeasurePage'),
    import('./pages/ServiceTestPage'),
    import('./pages/TrafficGenPage'),
  ]);
}, 60_000);

beforeEach(() => {
  daemonAnswers(HEALTHY);
  useAuthStore.setState({ isAuthenticated: true });
});

afterEach(async () => {
  cleanup();
  getQueryClient().clear();
  useShellStore.setState({ helpRoute: null, settingsOpen: false, paletteOpen: false });
  await i18n.changeLanguage('en');
});

describe('one top-of-shell pattern (#1268)', () => {
  it.each([...TEST_ROUTES, ...OTHER_ROUTES])(
    '%s renders nothing above its page header',
    async (path) => {
      await open(path);
      const main = document.getElementById('main-content');
      expect(main?.querySelectorAll('header')).toHaveLength(1);
      expect(main?.querySelector('header')).toHaveAttribute('data-testid', 'page-header');
    },
  );

  it.each(TEST_ROUTES)('%s carries the run controls, under its header', async (path) => {
    const title = await open(path);
    const controls = screen.getByTestId('test-run-controls');
    for (const id of ['interface-select', 'peer-input', 'peer-port-input', 'start-test-button']) {
      expect(within(controls).getByTestId(id)).toBeInTheDocument();
    }
    expect(title.compareDocumentPosition(controls)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  // A Start button here could only ever run another page's test.
  it.each(OTHER_ROUTES)('%s has no run controls', async (path) => {
    await open(path);
    expect(screen.queryByTestId('test-run-controls')).not.toBeInTheDocument();
  });

  it('keeps the shell controls on the rail and Refresh on the page', async () => {
    await open('/reflector', 'reflector');
    for (const id of [
      'rail-status',
      'rail-theme',
      'rail-sign-out',
      'rail-help',
      'rail-settings',
      'rail-product-slot',
    ]) {
      expect(rail().getByTestId(id)).toBeInTheDocument();
    }
    expect(rail().queryByTestId('rail-refresh')).not.toBeInTheDocument();
    expect(
      within(screen.getByTestId('page-header')).getByTestId('page-refresh'),
    ).toBeInTheDocument();
  });

  it('switches the palette from the rail', async () => {
    await open('/reflector', 'reflector');
    const dark = () => document.documentElement.classList.contains('dark');
    const before = dark();
    fireEvent.click(rail().getByTestId('rail-theme'));
    expect(dark()).toBe(!before);
    fireEvent.click(rail().getByTestId('rail-theme'));
    expect(dark()).toBe(before);
  });
});

describe('the shell follows the route and the role', () => {
  it('names the tab after the page on every navigation (#1260)', async () => {
    await open('/reflector');
    expect(document.title).toBe('Reflector · Stem');
    for (const [item, title] of [
      ['nav-item-results', 'Results · Stem'],
      ['nav-item-tests/benchmark', 'Throughput (RFC 2544) · Stem'],
    ] as const) {
      fireEvent.click(rail().getByTestId(item));
      await waitFor(() => expect(document.title).toBe(title));
    }
  });

  // A stem runs in one role at a time, so the rail offers only that role's
  // pages and `/` lands on the first of them (#2178).
  it.each([
    ['test_master', [...TEST_ROUTES, '/devices', '/campaigns', '/results'], '/tests/benchmark'],
    ['reflector', ['/reflector', '/results'], '/reflector'],
  ] as const)('gives a %s only its own pages', async (role, pages, landing) => {
    await open('/', role);
    expect(window.location.pathname).toBe(landing);
    const items = rail()
      .getAllByTestId(/^nav-item-/)
      .map((item) => item.dataset.testid);
    expect(items.sort()).toEqual(pages.map((page) => `nav-item-${page.slice(1)}`).sort());
    expect(rail().queryAllByText('Tests', { exact: true })).toHaveLength(
      role === 'test_master' ? 1 : 0,
    );
  });

  it('has no account page', async () => {
    expect(await open('/account/security')).toHaveTextContent('Page not found');
  });

  it.each(['/tests/benchmark', '/tests/certify'])(
    'puts no pitch over %s on Professional',
    async (path) => {
      const licensed = ['rfc2544', 'rfc2889', 'rfc6349', 'tsn'];
      daemonAnswers({ ...HEALTHY, '/api/v1/license': json({ features: licensed }) });
      await open(path);
      expect(screen.queryByTestId('module-gate')).not.toBeInTheDocument();
    },
  );

  it('pitches the module on Free', async () => {
    daemonAnswers({ ...HEALTHY, '/api/v1/license': json({ features: [] }) });
    await open('/tests/benchmark');
    expect(screen.getByTestId('module-gate')).toBeInTheDocument();
  });
});

describe('a daemon that does not answer well', () => {
  it('renders the shell when every request fails, and says it is disconnected', async () => {
    everyCall(async () => {
      throw new TypeError('Failed to fetch');
    });
    expect(await open('/reflector', 'reflector')).toHaveTextContent('Reflector');
    await waitFor(() =>
      expect(rail().getByTestId('rail-status')).toHaveTextContent('Disconnected'),
    );
  });

  it('renders the shell before any request is answered', async () => {
    everyCall(() => new Promise<Response>(() => {}));
    expect(await open('/reflector', 'reflector')).toHaveTextContent('Reflector');
  });

  it.each([
    ['a refused interface list', '/api/v1/interfaces', json({ message: 'boom' }, 500)],
    ['no interfaces', '/api/v1/interfaces', json([])],
    ['unreadable stats', '/api/v1/stats', async () => new Response('not valid json{{{')],
  ] as const)('keeps the page through %s', async (_name, path, answer) => {
    daemonAnswers({ ...HEALTHY, [path]: answer });
    const title = await open('/reflector', 'reflector');
    await waitFor(() =>
      expect(
        vi.mocked(global.fetch).mock.calls.some(([input]) => String(input).includes(path)),
      ).toBe(true),
    );
    expect(title).toBeInTheDocument();
    expect(title).toHaveTextContent('Reflector');
  });
});

describe('help for the page it is opened on', () => {
  const TOPICS = {
    '/reflector': 'Reflector',
    '/tests/benchmark': 'Throughput Test',
    '/tests/servicetest': 'Y.1564 Service Configuration Test',
    '/tests/trafficgen': 'Custom Traffic Stream',
    '/tests/measure': 'UDP Probe',
    '/tests/certify': 'TSN Round-Trip Latency Test',
    '/devices': 'Devices',
    '/campaigns': 'Campaigns',
    '/results': 'Results',
  };
  const SPANISH: Record<string, string> = {
    Campaigns: 'Campañas',
    Devices: 'Dispositivos',
    Results: 'Resultados',
  };
  const cases = ['en', 'es'].flatMap((language) =>
    Object.entries(TOPICS).map(
      ([path, topic]) => [language, path, (language === 'es' && SPANISH[topic]) || topic] as const,
    ),
  );

  it.each(cases)('in %s on %s, from the header and the rail', async (language, path, topic) => {
    await i18n.changeLanguage(language);
    await open(path);
    for (const opener of [
      screen.getByTestId('page-header-help-button'),
      rail().getByTestId('rail-help'),
    ]) {
      act(() => opener.focus());
      fireEvent.click(opener);
      const drawer = await screen.findByTestId('help-drawer');
      expect(drawer).toHaveTextContent(topic);
      const search = within(drawer).getByRole('searchbox');
      await waitFor(() => expect(search).toHaveFocus());
      fireEvent.keyDown(search, { key: 'Escape' });
      await waitFor(() => expect(screen.queryByTestId('help-drawer')).not.toBeInTheDocument());
      await waitFor(() => expect(opener).toHaveFocus());
    }
  });

  it('follows a trailing-slash route, and stays closed through browser history', async () => {
    await open('/tests/benchmark/');
    const help = () => fireEvent.click(screen.getByTestId('page-header-help-button'));
    const closed = () => expect(screen.queryByTestId('help-drawer')).not.toBeInTheDocument();
    const title = (text: string) =>
      waitFor(() => expect(screen.getByTestId('page-header-title')).toHaveTextContent(text));

    help();
    expect(await screen.findByTestId('help-drawer')).toHaveTextContent('Throughput Test');
    fireEvent.click(rail().getByTestId('nav-item-tests/measure'));
    await title('UDP probe');
    await waitFor(closed);

    help();
    expect(await screen.findByTestId('help-drawer')).toHaveTextContent('UDP Probe');
    act(() => window.history.back());
    await title('Throughput');
    await waitFor(closed);
    act(() => window.history.forward());
    await title('UDP probe');
    closed();
  });
});

describe('the controls act on the daemon', () => {
  const posted = (path: string) =>
    vi
      .mocked(global.fetch)
      .mock.calls.filter(([input, init]) => String(input) === path && init?.method === 'POST')
      .map(([, init]) => JSON.parse(String(init?.body ?? 'null')) as unknown);

  // The Reflector page's Start means "reflect", whatever a test page has ticked.
  it('starts the reflector alone, and stops it', async () => {
    let testStatus = 'idle';
    daemonAnswers({
      ...HEALTHY,
      '/api/v1/interfaces': json([{ ...INTERFACE, approved: true }]),
      '/api/v1/stats': () => json({ uptime: 5, testStatus })(),
      '/api/v1/test/start': () => {
        testStatus = 'running';
        return json({ status: 'started' })();
      },
      '/api/v1/auth/csrf-token': json({ token: 'csrf-1' }),
      '/api/v1/test/stop': json({ status: 'stopped' }),
    });
    await open('/reflector', 'reflector');

    const start = await screen.findByTestId('reflector-start-button');
    await waitFor(() => expect(start).toBeEnabled());
    fireEvent.click(start);

    await waitFor(() => expect(posted('/api/v1/test/start')).toHaveLength(1));
    expect(posted('/api/v1/test/start')[0]).toMatchObject({ interface: 'eth-test0' });
    expect(JSON.stringify(posted('/api/v1/test/start')[0])).toContain('reflect');
    expect(JSON.stringify(posted('/api/v1/test/start')[0])).not.toContain('rfc2544');

    // Stop appears on the next stats poll, a second apart: findBy's default wait.
    fireEvent.click(await screen.findByTestId('reflector-stop-button', {}, { timeout: 4000 }));
    await waitFor(() => expect(posted('/api/v1/test/stop')).toHaveLength(1));
  });

  it('opens and closes the command palette from the keyboard', async () => {
    await open('/tests/benchmark');

    fireEvent.keyDown(document, { key: 'k', ctrlKey: true });
    expect(await screen.findByRole('dialog')).toBeInTheDocument();

    fireEvent.keyDown(document, { key: 'k', ctrlKey: true });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it('opens settings from the rail and closes them', async () => {
    await open('/reflector', 'reflector');

    fireEvent.click(rail().getByTestId('rail-settings'));
    const drawer = await screen.findByTestId('settings-drawer');
    fireEvent.keyDown(drawer, { key: 'Escape' });

    await waitFor(() => expect(useShellStore.getState().settingsOpen).toBe(false));
  });

  it('says so when the daemon could not end the session, until dismissed', async () => {
    daemonAnswers({ ...HEALTHY, '/api/v1/auth/logout': json({ message: 'boom' }, 500) });
    await open('/reflector', 'reflector');

    fireEvent.click(rail().getByTestId('rail-sign-out'));

    const notice = await screen.findByTestId('logout-error');
    expect(screen.getByTestId('page-header-title')).toBeInTheDocument();
    fireEvent.click(within(notice).getByRole('button', { name: 'Close' }));
    expect(screen.queryByTestId('logout-error')).not.toBeInTheDocument();
  });
});
