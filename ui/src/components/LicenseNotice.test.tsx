/**
 * The end of a paid license on every page: when it says something, how loudly,
 * and that it says when, what stays and how to renew.
 */
import type { ActionErrorValue } from '@mustardseednetworks/ui-shared/ActionError';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactElement } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LicenseProvider } from '../contexts/LicenseContext';
import i18n from '../i18n';
import { browserInDenver } from '../test/browserInDenver';
import type { LicenseStatus } from '../types/generated/license-status';
import { LicenseNotice } from './LicenseNotice';

const mockFetch = vi.fn<() => Promise<Response>>();
vi.mock('../stores/auth-store', () => ({
  authFetch: (): Promise<Response> => mockFetch(),
}));

const pro: LicenseStatus = {
  activated: true,
  isTrialMode: false,
  tier: 2,
  tierName: 'Professional',
  term: 'active',
  trialAvailable: false,
  daysRemaining: 90,
  expiresAt: '2027-01-15T02:00:00Z',
  features: ['reflector', 'rfc2544'],
  deviceHash: 'abc123',
  saved: true,
};

/** A license or trial that is saved and grants nothing, as the daemon answers it. */
const off = {
  ...pro,
  activated: false,
  term: undefined,
  expiresAt: undefined,
  daysRemaining: 0,
  features: ['reflector'],
};
const expired: LicenseStatus = {
  ...off,
  term: 'expired',
  reason: 'expired',
  expiresAt: pro.expiresAt,
};
const trialEnded: LicenseStatus = {
  ...off,
  isTrialMode: true,
  tierName: 'Trial',
  reason: 'trial_ended',
  expiresAt: '2026-12-01T10:00:00Z',
};

async function renderWith(status: LicenseStatus): Promise<void> {
  const json = vi.fn(() => Promise.resolve(status));
  mockFetch.mockResolvedValue({ ok: true, json } as unknown as Response);
  render(
    <LicenseProvider>
      <LicenseNotice />
    </LicenseProvider>,
  );
  await waitFor(() => expect(json).toHaveBeenCalled());
}

describe('LicenseNotice', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
    browserInDenver();
  });
  afterEach(() => {
    vi.restoreAllMocks();
    sessionStorage.clear();
    localStorage.clear();
  });

  it.each([
    ['ending', 30, 'in 30 days'],
    ['last_days', 7, 'in 7 days'],
    ['last_days', 1, 'in less than a day.'],
    ['last_days', 0, 'in less than a day.'],
  ] as const)('warns while the license is %s, %i days before the end', async (term, days, text) => {
    await renderWith({ ...pro, term, daysRemaining: days });

    const notice = await screen.findByTestId('license-notice');
    expect(notice).toHaveTextContent('Your license ends on Jan 14, 2027, 7:00 PM');
    expect(notice).toHaveTextContent(text);
    expect(notice).toHaveTextContent('To renew, contact Mustard Seed Networks');
  });

  it('says when an expired license ended and what stays', async () => {
    await renderWith(expired);

    const notice = await screen.findByTestId('license-notice');
    expect(notice).toHaveTextContent('Your license expired on Jan 14, 2027, 7:00 PM');
    expect(notice).toHaveTextContent('but a PDF report of them needs a license.');
    expect(notice).toHaveTextContent('To renew, contact Mustard Seed Networks');
  });

  it('is silent while the end is far off, and without a license', async () => {
    await renderWith(pro);
    expect(screen.queryByTestId('license-notice')).toBeNull();
  });

  it.each([
    ['30 days before the end', 30, 'ending', 'in 30 days'],
    ['7 days before the end', 7, 'last_days', 'in 7 days'],
    ['at the end', 0, 'expired', 'Your license expired on'],
  ])('is right %s without waiting for the hourly refresh', async (_, days, term, text) => {
    vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-12-01T00:00:00Z') });
    try {
      const mark = Date.now() + 10 * 60 * 1000;
      const expiresAt = new Date(mark + days * 24 * 60 * 60 * 1000).toISOString();
      await renderWith({ ...pro, expiresAt });
      const after =
        term === 'expired'
          ? { ...expired, expiresAt }
          : { ...pro, expiresAt, term, daysRemaining: days };
      mockFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve(after) } as Response);

      await act(() => vi.advanceTimersByTimeAsync(9 * 60 * 1000));
      expect(screen.queryByTestId('license-notice')).toBeNull();
      await act(() => vi.advanceTimersByTimeAsync(2 * 60 * 1000));
      expect(screen.getByTestId('license-notice')).toHaveTextContent(text);
    } finally {
      vi.useRealTimers();
    }
  });

  it('plans no refresh beyond what setTimeout can wait for', async () => {
    const plan = vi.spyOn(window, 'setTimeout');
    await renderWith({ ...pro, expiresAt: '2099-01-15T02:00:00Z' });
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(plan).toHaveBeenCalled();
    for (const [, wait] of plan.mock.calls) {
      expect(wait ?? 0).toBeLessThan(2 ** 31);
    }
    plan.mockRestore();
  });

  it('appears once a test is refused', async () => {
    mockFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve(pro) } as Response);
    const page = (startError: ActionErrorValue | null): ReactElement => (
      <LicenseProvider startError={startError}>
        <LicenseNotice />
      </LicenseProvider>
    );
    const { rerender } = render(page(null));
    await waitFor(() => expect(mockFetch).toHaveBeenCalled());

    mockFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve(expired) } as Response);
    rerender(page({ message: 'The rfc2544 test needs a Pro license.' }));
    expect(await screen.findByTestId('license-notice')).toHaveTextContent('Your license expired');
  });

  it('keeps the newest answer when an older one arrives late', async () => {
    let late: (response: Response) => void = () => undefined;
    mockFetch.mockReturnValueOnce(
      new Promise((resolve) => {
        late = resolve;
      }),
    );
    render(
      <LicenseProvider>
        <LicenseNotice />
      </LicenseProvider>,
    );
    mockFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve(expired) } as Response);
    act(() => void window.dispatchEvent(new Event('focus')));
    await screen.findByTestId('license-notice');

    await act(async () => late({ ok: true, json: () => Promise.resolve(pro) } as Response));
    expect(screen.getByTestId('license-notice')).toBeInTheDocument();
  });

  it('can be closed for this session before the last 7 days, for this license', async () => {
    const ending = { ...pro, term: 'ending', daysRemaining: 20 };
    await renderWith(ending);
    fireEvent.click(await screen.findByRole('button', { name: 'Close until you open Stem again' }));
    expect(screen.queryByTestId('license-notice')).toBeNull();

    cleanup();
    await renderWith(ending);
    expect(screen.queryByTestId('license-notice')).toBeNull();

    cleanup();
    await renderWith({ ...ending, expiresAt: '2028-01-15T02:00:00Z' });
    expect(await screen.findByTestId('license-notice')).toBeInTheDocument();
  });

  it.each([
    ['in its last days', { ...pro, term: 'last_days', daysRemaining: 3 }],
    ['expired', expired],
    ['withdrawn', { ...off, reason: 'withdrawn' }],
    ['damaged', { ...off, reason: 'wrong_device' }],
  ] as const)('cannot be closed while the license is %s', async (_, status) => {
    sessionStorage.setItem('stem-license-notice-closed', pro.expiresAt ?? '');
    localStorage.setItem('stem-trial-notice-closed', '');
    await renderWith(status);
    expect(await screen.findByTestId('license-notice')).toBeInTheDocument();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it.each([
    ['the window gets focus', () => window.dispatchEvent(new Event('focus'))],
    ['an hour passes', () => vi.advanceTimersByTime(60 * 60 * 1000)],
  ])('appears on a page left open once %s', async (_, happens) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      await renderWith(pro);
      expect(screen.queryByTestId('license-notice')).toBeNull();

      const ending = { ...pro, term: 'ending', daysRemaining: 30 };
      mockFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve(ending) } as Response);
      act(() => void happens());

      expect(await screen.findByTestId('license-notice')).toHaveTextContent('in 30 days');
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([
    [
      'wrong_device',
      'an earlier version or another device saved it',
      'cannot be started again',
      'la guardó una versión anterior u otro dispositivo',
      'no se puede volver a iniciar',
    ],
    [
      'withdrawn',
      'no longer valid',
      'in Settings > License',
      'ya no es válida',
      'en Configuración > Licencia',
    ],
    [
      'newer_version',
      'A newer version of Stem',
      'Install the newer version again',
      'Una versión más reciente de Stem',
      'Vuelva a instalar la versión de Stem que guardó la licencia',
    ],
    [
      'not_in_force',
      'not in force',
      'in Settings > License',
      'no está en vigor',
      'en Configuración > Licencia',
    ],
    [
      'trial_start',
      'no valid start date',
      'date and time',
      'fecha de inicio válida',
      'la fecha y la hora',
    ],
    [
      'trial_ended',
      'trial has ended',
      'in Settings > License',
      'prueba ha terminado',
      'en Configuración > Licencia',
    ],
    ['unreadable', 'cannot read', 'stem logs', 'no puede leer', 'stem logs'],
    [
      'no_machine_id',
      'no valid machine ID',
      'systemd-machine-id-setup',
      'máquina válido',
      'systemd-machine-id-setup',
    ],
    ['unavailable', 'could not start', 'stem logs', 'no pudo iniciarse', 'stem logs'],
  ] as const)('says why with %s, and what to do', async (reason, why, next, porQue, siguiente) => {
    const status = { ...off, reason };
    await renderWith(status);
    const notice = await screen.findByTestId('license-notice');
    expect(notice).toHaveTextContent(why);
    expect(notice).toHaveTextContent(next);

    await act(() => i18n.changeLanguage('es'));
    expect(notice).toHaveTextContent(porQue);
    expect(notice).toHaveTextContent(siguiente);
  });

  it('is silent on a host without a machine ID that never had a license', async () => {
    await renderWith({ ...off, reason: 'no_machine_id', saved: false });
    expect(screen.queryByTestId('license-notice')).toBeNull();
  });

  it('is closed for one ended trial, in this browser', async () => {
    await renderWith(trialEnded);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Do not show this again in this browser' }),
    );
    expect(screen.queryByTestId('license-notice')).toBeNull();

    cleanup();
    sessionStorage.clear();
    await renderWith(trialEnded);
    expect(screen.queryByTestId('license-notice')).toBeNull();

    cleanup();
    await renderWith({ ...trialEnded, expiresAt: '2027-12-01T10:00:00Z' });
    expect(await screen.findByTestId('license-notice')).toBeInTheDocument();

    cleanup();
    await renderWith(pro);
    expect(screen.queryByTestId('license-notice')).toBeNull();
  });
});
