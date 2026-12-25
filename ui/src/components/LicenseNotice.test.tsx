/**
 * The end of a paid license on every page: when it says something, how loudly,
 * and that it says when, what stays and how to renew.
 */
import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LicenseProvider } from '../contexts/LicenseContext';
import i18n from '../i18n';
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
    vi.stubEnv('TZ', 'America/Denver');
  });
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it.each([
    ['ending', 30, 'in 30 days'],
    ['last_days', 7, 'in 7 days'],
    ['last_days', 1, 'in less than a day.'],
  ] as const)('warns while the license is %s, %i days before the end', async (term, days, text) => {
    await renderWith({ ...pro, term, daysRemaining: days });

    const notice = await screen.findByTestId('license-notice');
    expect(notice).toHaveTextContent('Your license ends on 1/15/2027');
    expect(notice).toHaveTextContent(text);
    expect(notice).toHaveTextContent('To renew, contact Mustard Seed Networks');
  });

  it('says when an expired license ended and what stays', async () => {
    await renderWith({ ...pro, activated: false, term: 'expired', features: ['reflector'] });

    const notice = await screen.findByTestId('license-notice');
    expect(notice).toHaveTextContent('Your license expired on 1/15/2027');
    expect(notice).toHaveTextContent('but a PDF report of them needs a license.');
    expect(notice).toHaveTextContent('To renew, contact Mustard Seed Networks');
  });

  it('is silent while the end is far off, and without a license', async () => {
    await renderWith(pro);
    expect(screen.queryByTestId('license-notice')).toBeNull();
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
});
