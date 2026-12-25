/**
 * The Devices page against a fake daemon: every control is pressed, and what
 * is asserted is the request it sent or what the page then says.
 */
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import i18n from '../i18n';
import type { Device, DeviceProbe } from '../lib/devices';
import { useVlanStore } from '../stores/vlan-store';
import { type InterfaceInfo, initialStats } from '../types/api';
import { DevicesPage } from './DevicesPage';
import { renderWithQueries } from './runHistoryHarness';

interface Refusal {
  status: number;
  body: { code: string; message: string; hint?: string; field?: string };
}

const { daemon } = vi.hoisted(() => ({
  daemon: {
    licensed: true,
    devices: [] as unknown[],
    limit: 100,
    sent: [] as { method: string; path: string; body: unknown }[],
    refuse: {} as Record<string, Refusal | undefined>,
    probe: (): Promise<Response> => Promise.resolve(new Response()),
  },
}));

vi.mock('../contexts/LicenseContext', () => ({
  useLicense: () => ({
    hasFeature: (feature: string) => daemon.licensed && feature === 'campaigns',
    loading: false,
  }),
}));

vi.mock('../contexts/RoleContext', () => ({ useRole: () => ({ role: 'test_master' }) }));

vi.mock('../stores/auth-store', async (original) => ({
  ...(await original<object>()),
  authFetch: (path: string, init: RequestInit = {}): Promise<Response> => {
    const method = init.method ?? 'GET';
    const refusal = daemon.refuse[method];
    if (method !== 'GET') {
      const body: unknown = init.body ? JSON.parse(String(init.body)) : undefined;
      daemon.sent.push({ method, path, body });
      if (refusal === undefined && path.endsWith('/probe')) return daemon.probe();
      if (refusal === undefined && method === 'POST') {
        daemon.devices = [...daemon.devices, { ...(body as object), id: 'new' }];
      }
      if (refusal === undefined && path.endsWith('/pairing')) {
        const pairing = method === 'PUT' ? { fingerprint: 'AB:CD' } : undefined;
        daemon.devices = daemon.devices.map((d) =>
          path.includes(`/${(d as Device).id}/`) ? { ...(d as Device), pairing } : d,
        );
      } else if (refusal === undefined && method === 'DELETE') {
        daemon.devices = daemon.devices.filter((d) => !path.endsWith(`/${(d as Device).id}`));
      }
      if (refusal === undefined && method === 'PUT' && !path.endsWith('/pairing')) {
        daemon.devices = daemon.devices.map((d) =>
          path.endsWith(`/${(d as Device).id}`) ? { ...(d as Device), ...(body as object) } : d,
        );
      }
    }
    if (refusal) return Promise.resolve(Response.json(refusal.body, { status: refusal.status }));
    if (method === 'DELETE') return Promise.resolve(new Response(null, { status: 204 }));
    return Promise.resolve(Response.json({ devices: daemon.devices, limit: daemon.limit }));
  },
}));

vi.mock('../lib/stepUp', () => ({
  stepUpHeaders: (password: string) => Promise.resolve({ 'X-Test-Password': password }),
}));

const device = (id: string, name: string, address: string): Device => ({
  id,
  name,
  address,
  port: 3842,
  createdAt: '2026-12-22T10:00:00Z',
  updatedAt: '2026-12-22T10:00:00Z',
});

const probed = (probe: Partial<DeviceProbe> & Pick<DeviceProbe, 'answer'>): Promise<Response> =>
  Promise.resolve(
    Response.json({ framesSent: 5, framesReceived: 0, probedAt: '2026-12-22T10:00:00Z', ...probe }),
  );

const setSelectedInterface = vi.fn();
const onRefresh = vi.fn();

async function open(overrides: Partial<AppContextValue> = {}): Promise<void> {
  const context = {
    interfaces: [
      { name: 'eth0', mac: '', speed: 1000, approved: true },
      { name: 'eth1', mac: '', speed: 1000, approved: true },
    ] as unknown as InterfaceInfo[],
    selectedInterface: 'eth0',
    setSelectedInterface,
    stats: initialStats,
    onRefresh,
    ...overrides,
  } as unknown as AppContextValue;
  renderWithQueries(
    <AppContext.Provider value={context}>
      <DevicesPage />
    </AppContext.Provider>,
  );
  await screen.findByTestId('devices-card');
}

const row = (id: string): HTMLElement => screen.getByTestId(`device-row-${id}`);

beforeEach(() => {
  Object.assign(daemon, {
    licensed: true,
    devices: [device('a', 'Bergen', '192.0.2.11'), device('b', 'Oslo', '192.0.2.10')],
    limit: 100,
    sent: [],
    refuse: {},
    probe: () => probed({ answer: 'answered', framesReceived: 5 }),
  });
});

afterEach(async () => {
  cleanup();
  vi.clearAllMocks();
  useVlanStore.setState({ id: '', priority: 0, source: '' });
  await i18n.changeLanguage('en');
});

describe('adding, changing and removing a device', () => {
  it('adds the device that was entered', async () => {
    daemon.devices = [];
    await open();
    expect(screen.getByText('No devices yet')).toBeVisible();
    await userEvent.click(screen.getByTestId('device-add'));
    const save = screen.getByTestId('device-save');
    expect(save).toBeDisabled();
    await userEvent.type(screen.getByTestId('device-name'), ' Oslo ');
    await userEvent.type(screen.getByTestId('device-address'), ' 192.0.2.10 ');
    expect(screen.getByTestId('device-port')).toHaveValue(3842);
    await userEvent.click(save);

    expect(await screen.findByTestId('device-row-new')).toHaveTextContent('192.0.2.10:3842');
    expect(daemon.sent).toEqual([
      {
        method: 'POST',
        path: '/api/v1/devices',
        body: { name: 'Oslo', address: '192.0.2.10', port: 3842 },
      },
    ]);
    expect(screen.queryByTestId('device-dialog')).toBeNull();
  });

  it('changes only the device it was opened for', async () => {
    await open();
    await userEvent.click(screen.getByTestId('device-edit-b'));
    const name = screen.getByTestId('device-name');
    expect(name).toHaveValue('Oslo');
    expect(screen.getByTestId('device-address')).toHaveValue('192.0.2.10');
    await userEvent.clear(name);
    await userEvent.type(name, 'Oslo 2');
    await userEvent.click(screen.getByTestId('device-save'));

    await waitFor(() => expect(row('b')).toHaveTextContent('Oslo 2'));
    expect(daemon.sent).toEqual([
      {
        method: 'PUT',
        path: '/api/v1/devices/b',
        body: { name: 'Oslo 2', address: '192.0.2.10', port: 3842 },
      },
    ]);
    expect(row('a')).toHaveTextContent('Bergen');
  });

  it('shows a refusal at its field and keeps what was entered', async () => {
    daemon.refuse.POST = {
      status: 400,
      body: {
        code: 'invalid_input',
        message: 'Stem cannot test an IPv6 address.',
        hint: 'Enter an IPv4 address.',
        field: 'address',
      },
    };
    await open();
    await userEvent.click(screen.getByTestId('device-add'));
    await userEvent.type(screen.getByTestId('device-name'), 'Oslo');
    const address = screen.getByTestId('device-address');
    await userEvent.type(address, '2001:db8::1');
    await userEvent.click(screen.getByTestId('device-save'));

    await waitFor(() => expect(address).toBeInvalid());
    expect(address).toHaveAccessibleDescription(
      expect.stringContaining('Stem cannot test an IPv6 address. Enter an IPv4 address.'),
    );
    expect(address).toHaveValue('2001:db8::1');
    expect(screen.queryByTestId('device-error')).toBeNull();
  });

  it('shows a refusal that names no field below the form', async () => {
    daemon.refuse.POST = {
      status: 409,
      body: { code: 'conflict', message: 'There are already 100 devices.' },
    };
    await open();
    await userEvent.click(screen.getByTestId('device-add'));
    await userEvent.type(screen.getByTestId('device-name'), 'Oslo');
    await userEvent.type(screen.getByTestId('device-address'), '192.0.2.1');
    await userEvent.click(screen.getByTestId('device-save'));
    expect(await screen.findByTestId('device-error')).toHaveTextContent('already 100 devices');
  });

  it.each(['0', '65536', '1.5', ''])('does not save port "%s"', async (port) => {
    await open();
    await userEvent.click(screen.getByTestId('device-edit-b'));
    const input = screen.getByTestId('device-port');
    await userEvent.clear(input);
    if (port) await userEvent.type(input, port);
    expect(input).toBeInvalid();
    expect(screen.getByTestId('device-save')).toBeDisabled();
  });

  it('saves nothing when the dialog is cancelled', async () => {
    await open();
    await userEvent.click(screen.getByTestId('device-edit-b'));
    await userEvent.type(screen.getByTestId('device-name'), ' 2');
    await userEvent.click(screen.getByTestId('device-cancel'));
    expect(screen.queryByTestId('device-dialog')).toBeNull();
    expect(daemon.sent).toEqual([]);
  });

  it('removes a device only once it is confirmed', async () => {
    await open();
    await userEvent.click(screen.getByTestId('device-remove-b'));
    let dialog = screen.getByRole('dialog', { name: 'Remove Oslo?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(daemon.sent).toEqual([]);

    await userEvent.click(screen.getByTestId('device-remove-b'));
    dialog = screen.getByRole('dialog', { name: 'Remove Oslo?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(screen.queryByTestId('device-row-b')).toBeNull());
    expect(daemon.sent).toEqual([{ method: 'DELETE', path: '/api/v1/devices/b', body: undefined }]);
    expect(row('a')).toBeVisible();
  });

  it('says why a device could not be removed, and still lists it', async () => {
    daemon.refuse.DELETE = {
      status: 500,
      body: { code: 'internal', message: 'The device list could not be saved.' },
    };
    await open();
    await userEvent.click(screen.getByTestId('device-remove-b'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }),
    );
    expect(await screen.findByTestId('devices-action-error')).toHaveTextContent(
      'could not be saved',
    );
    expect(row('b')).toBeVisible();
  });
});

describe('probing a device', () => {
  it('probes that device from the chosen interface and says what came back', async () => {
    daemon.probe = () => probed({ answer: 'answered', framesReceived: 4, rttAvgUs: 1312.5 });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-b'));
    const result = await within(row('b')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('Answered');
    expect(result).toHaveTextContent('4 of 5 frames came back · 1.313 ms round trip on average');
    expect(within(row('a')).queryByTestId('device-probe-result')).toBeNull();
    expect(daemon.sent).toEqual([
      { method: 'POST', path: '/api/v1/devices/b/probe', body: { interface: 'eth0' } },
    ]);
  });

  it.each([
    ['en', 'answered', undefined, 'Answered on VLAN 100'],
    ['en', 'answered', 'AB:CD', 'The paired reflector answered on VLAN 100'],
    ['en', 'no_answer', undefined, 'No answer on VLAN 100'],
    ['es', 'answered', undefined, 'Respondió en la VLAN 100'],
    ['es', 'no_answer', undefined, 'Sin respuesta en la VLAN 100'],
  ] as const)(
    'asks on the VLAN that the tests use, and names it (%s, %s)',
    async (language, answer, fingerprint, want) => {
      await i18n.changeLanguage(language);
      daemon.probe = () =>
        probed({
          answer,
          vlanId: 100,
          ...(fingerprint ? { fingerprint } : {}),
          ...(answer === 'no_answer'
            ? { failure: { code: 'no_return_vlan', values: { vlan: 100 } } }
            : { framesReceived: 5 }),
        });
      useVlanStore.setState({ id: '100', priority: 5, source: '192.0.2.77' });
      await open();
      expect(screen.getByTestId('vlan-id-input')).toHaveValue('100');
      await userEvent.click(screen.getByTestId('device-probe-a'));
      expect(await within(row('a')).findByTestId('device-probe-result')).toHaveTextContent(want);
      expect(daemon.sent[0]?.body).toEqual({
        interface: 'eth0',
        vlanId: 100,
        vlanPriority: 5,
        vlanSource: '192.0.2.77',
      });
    },
  );

  it('does not ask on a VLAN that cannot be', async () => {
    await open();
    await userEvent.type(screen.getByTestId('vlan-id-input'), '5000');
    expect(screen.getByTestId('device-probe-a')).toBeDisabled();
    expect(screen.getByTestId('probe-blocked-reason')).toBeVisible();
  });

  it('does not call a silent device down', async () => {
    daemon.probe = () =>
      probed({ answer: 'no_answer', message: 'daemon text', failure: { code: 'no_return' } });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('No answer');
    expect(result).toHaveTextContent('on without a reflector on this port');
  });

  it.each([
    ['en', 'this computer has no route to it', 'needs a gateway'],
    ['es', 'este equipo no tiene ninguna ruta hacia ella', 'necesita una puerta de enlace'],
  ])("names a missing route in the reader's language (%s)", async (language, why, next) => {
    await i18n.changeLanguage(language);
    daemon.probe = () => probed({ answer: 'no_answer', failure: { code: 'no_route' } });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent(why);
    expect(result).toHaveTextContent(next);
  });

  it('says when this computer has no way to the device', async () => {
    daemon.probe = () =>
      probed({
        answer: 'no_answer',
        framesSent: 0,
        message: 'There is no route to the peer.',
        hint: 'Check the routes.',
      });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('No answer');
    expect(result).toHaveTextContent('There is no route to the peer. Check the routes.');
  });

  it('says when it was the paired reflector that answered', async () => {
    daemon.probe = () => probed({ answer: 'answered', framesReceived: 5, fingerprint: 'AB:CD' });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('The paired reflector answered');
  });

  it('says how to reach a paired reflector that could not be asked', async () => {
    daemon.devices = [{ ...device('a', 'Bergen', '192.0.2.11'), pairing: { fingerprint: 'AB' } }];
    daemon.probe = () =>
      probed({ answer: 'no_answer', framesSent: 0, message: 'Not reached.', hint: 'Allow TCP.' });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('No answer');
    expect(result).toHaveTextContent('Not reached. Allow TCP.');
  });

  it('gives the reason of a probe that found out nothing', async () => {
    daemon.probe = () =>
      probed({ answer: 'failed', message: 'No privilege.', hint: 'Run setcap.' });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent('Probe failed');
    expect(result).toHaveTextContent('No privilege. Run setcap.');
  });

  it("gives that reason in the page's language when it has a code", async () => {
    await i18n.changeLanguage('es');
    daemon.probe = () =>
      probed({ answer: 'failed', message: 'English.', failure: { code: 'nothing_sent' } });
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    const { message, hint } = i18n.getResourceBundle('es', 'failures').nothing_sent;
    const result = await within(row('a')).findByTestId('device-probe-result');
    expect(result).toHaveTextContent(`${message} ${hint}`);
    expect(result).not.toHaveTextContent('English.');
  });

  it('probes one device at a time and can probe again after a refusal', async () => {
    let answer: (response: Response) => void = () => undefined;
    daemon.probe = () => new Promise((resolve) => (answer = resolve));
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    expect(screen.getByTestId('device-probe-b')).toBeDisabled();
    answer(
      Response.json({ code: 'session_conflict', message: 'A test is running.' }, { status: 409 }),
    );
    expect(await screen.findByTestId('devices-action-error')).toHaveTextContent(
      'A test is running.',
    );
    expect(screen.getByTestId('device-probe-b')).toBeEnabled();
  });

  it('drops what a probe found once the device is changed', async () => {
    await open();
    await userEvent.click(screen.getByTestId('device-probe-b'));
    await within(row('b')).findByTestId('device-probe-result');
    await userEvent.click(screen.getByTestId('device-edit-b'));
    await userEvent.click(screen.getByTestId('device-save'));
    await waitFor(() => expect(screen.queryByTestId('device-dialog')).toBeNull());
    expect(within(row('b')).queryByTestId('device-probe-result')).toBeNull();
  });

  it.each([
    [
      'while a test runs',
      { stats: { ...initialStats, testStatus: 'running' as const } },
      'running',
    ],
    ['with no interface chosen', { selectedInterface: '' }, 'Choose a network interface'],
  ])('is not possible %s, and says so', async (_when, overrides, reason) => {
    await open(overrides);
    expect(screen.getByTestId('device-probe-a')).toBeDisabled();
    expect(screen.getByTestId('probe-blocked-reason')).toHaveTextContent(reason);
  });

  it('offers to approve an interface the daemon refused', async () => {
    daemon.probe = () =>
      Promise.resolve(
        Response.json(
          { code: 'interface_not_approved', message: 'eth0 is not approved.' },
          { status: 403 },
        ),
      );
    await open();
    await userEvent.click(screen.getByTestId('device-probe-a'));
    expect(await screen.findByTestId('start-error-approve')).toBeEnabled();
  });

  it('chooses the interface to probe from', async () => {
    await open();
    await userEvent.selectOptions(screen.getByTestId('interface-select'), 'eth1');
    expect(setSelectedInterface).toHaveBeenCalledWith('eth1');
  });
});

describe('pairing', () => {
  it('pairs a device by its code, which is never shown, then forgets it', async () => {
    await open();
    expect(row('b')).toHaveTextContent('Not paired');
    await userEvent.click(screen.getByRole('button', { name: 'Pair Oslo' }));
    const code = screen.getByTestId('pair-device-code');
    expect(code).toHaveAttribute('type', 'password');
    await userEvent.type(code, '  THE-CODE ');
    expect(screen.getByTestId('pair-device-confirm')).toBeDisabled(); // until the password is there
    await userEvent.type(screen.getByTestId('pair-device-password'), 'secret');
    await userEvent.click(screen.getByTestId('pair-device-confirm'));

    await waitFor(() => expect(row('b')).toHaveTextContent('AB:CD'));
    expect(screen.queryByTestId('pair-device-dialog')).toBeNull();
    expect(row('a')).toHaveTextContent('Not paired');

    await userEvent.click(screen.getByRole('button', { name: 'Forget the pairing of Oslo' }));
    const confirm = screen.getByRole('dialog');
    expect(confirm).toHaveTextContent(/does not stop the code from working/);
    await userEvent.click(within(confirm).getByRole('button', { name: 'Forget pairing' }));
    await waitFor(() => expect(row('b')).toHaveTextContent('Not paired'));
    expect(daemon.sent).toEqual([
      { method: 'PUT', path: '/api/v1/devices/b/pairing', body: { code: 'THE-CODE' } },
      { method: 'DELETE', path: '/api/v1/devices/b/pairing', body: undefined },
    ]);
  });

  it('drops what a probe found when the pairing changes', async () => {
    await open();
    const probe = async (): Promise<void> => {
      await userEvent.click(screen.getByTestId('device-probe-b'));
      expect(await within(row('b')).findByTestId('device-probe-result')).toBeVisible();
    };
    const dropped = (): Promise<void> =>
      waitFor(() => expect(within(row('b')).queryByTestId('device-probe-result')).toBeNull());

    await probe();
    await userEvent.click(screen.getByTestId('device-pair-b'));
    await userEvent.type(screen.getByTestId('pair-device-code'), 'THE-CODE');
    await userEvent.type(screen.getByTestId('pair-device-password'), 'secret');
    await userEvent.click(screen.getByTestId('pair-device-confirm'));
    await dropped();

    await probe();
    await userEvent.click(screen.getByTestId('device-forget-b'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Forget pairing' }),
    );
    await dropped();
  });

  it('keeps a refused code to be corrected, and not the password', async () => {
    daemon.refuse.PUT = {
      status: 409,
      body: { code: 'conflict', message: 'This reflector is already paired as Bergen.' },
    };
    await open();
    await userEvent.click(screen.getByTestId('device-pair-b'));
    await userEvent.type(screen.getByTestId('pair-device-code'), 'THE-CODE');
    await userEvent.type(screen.getByTestId('pair-device-password'), 'secret');
    await userEvent.click(screen.getByTestId('pair-device-confirm'));
    expect(await screen.findByTestId('pair-device-error')).toHaveTextContent('paired as Bergen');
    expect(screen.getByTestId('pair-device-code')).toHaveValue('THE-CODE');
    expect(screen.getByTestId('pair-device-password')).toHaveValue('');
    await userEvent.click(screen.getByTestId('pair-device-cancel'));
    expect(screen.queryByTestId('pair-device-dialog')).toBeNull();
  });

  it('says a pairing that cannot be read is no pairing', async () => {
    daemon.devices = [{ ...device('b', 'Oslo', '192.0.2.10'), pairing: { damaged: true } }];
    await open();
    expect(row('b')).toHaveTextContent('the device is not tested');
    expect(screen.getByTestId('device-pair-b')).toBeEnabled();
    expect(screen.getByTestId('device-forget-b')).toBeEnabled();
  });
});

describe('what the page says', () => {
  it('lets a lapsed licence see and remove devices, and nothing else', async () => {
    daemon.licensed = false;
    await open();
    expect(screen.getByTestId('devices-need-pro')).toBeVisible();
    expect(screen.getByTestId('device-add')).toBeDisabled();
    expect(screen.getByTestId('device-probe-a')).toBeDisabled();
    expect(screen.getByTestId('device-edit-a')).toBeDisabled();
    expect(screen.getByTestId('device-pair-a')).toBeDisabled();
    expect(screen.getByTestId('device-remove-a')).toBeEnabled();
  });

  it('says when the list is full', async () => {
    daemon.limit = 2;
    await open();
    expect(screen.getByTestId('devices-full')).toHaveTextContent('at most 2 devices');
    expect(screen.getByTestId('device-add')).toBeDisabled();
  });

  it('gives the daemon’s reason when the list cannot be read', async () => {
    daemon.refuse.GET = {
      status: 503,
      body: { code: 'unavailable', message: 'Stem cannot read its device list.' },
    };
    await open();
    expect(await screen.findByTestId('devices-error')).toHaveTextContent('cannot read');
    expect(screen.queryByText('No devices yet')).toBeNull();
    expect(screen.getByTestId('device-add')).toBeDisabled();
  });

  it('claims only an address of a device that is not paired, in Spanish too', async () => {
    await i18n.changeLanguage('es');
    daemon.probe = () => probed({ answer: 'answered', framesReceived: 5, rttAvgUs: 1500 });
    await open();
    expect(screen.getByText(/solo indica que algo contesta en esa dirección/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Sondear Oslo' }));
    const result = await screen.findByTestId('device-probe-result');
    expect(result).toHaveTextContent('Respondió');
    expect(result).toHaveTextContent('Volvieron 5 de 5 tramas · 1,5 ms');
  });
});
