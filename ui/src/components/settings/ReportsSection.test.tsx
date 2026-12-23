/** The fingerprint of the key that signs reports, and why it is missing. */

import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { REPORT_KEY_ENDPOINT } from '../../lib/maintenance';
import { useAuthStore } from '../../stores/auth-store';
import { ReportsSection } from './ReportsSection';

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  useAuthStore.setState({ isAuthenticated: true });
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

function answer(status: number, body: unknown): void {
  fetchMock.mockImplementation(async (url: string) => {
    if (url !== REPORT_KEY_ENDPOINT) throw new Error(`unexpected request to ${url}`);
    return new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    });
  });
}

describe('ReportsSection', () => {
  it.each([
    ['en', 'Key fingerprint'],
    ['es', 'Huella digital de la clave'],
  ])('shows the fingerprint in %s', async (language, label) => {
    await i18n.changeLanguage(language);
    answer(200, { fingerprint: 'AA:BB:CC' });
    render(<ReportsSection />);
    expect(await screen.findByTestId('report-key-fingerprint')).toHaveTextContent('AA:BB:CC');
    expect(screen.getByText(label)).toBeInTheDocument();
  });

  it('says why there is none', async () => {
    answer(500, {
      code: 'internal',
      message: 'The key that signs reports could not be used.',
      requestId: 'r1',
    });
    render(<ReportsSection />);
    expect(await screen.findByTestId('report-key-error')).toHaveTextContent(
      'The key that signs reports could not be used.',
    );
    expect(screen.queryByTestId('report-key-fingerprint')).not.toBeInTheDocument();
  });
});
