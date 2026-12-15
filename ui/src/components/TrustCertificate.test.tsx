/**
 * TrustCertificate.test.tsx — each button fetches its form of the certificate
 * without a session and saves it under the name the steps mention; a refusal
 * stays beside the buttons.
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { CERTIFICATE_ENDPOINT, TrustCertificate } from './TrustCertificate';

let fetchMock: ReturnType<typeof vi.fn>;
let saved: string[];

beforeEach(async () => {
  await i18n.changeLanguage('en');
  fetchMock = vi.fn(async () => new Response('-----BEGIN CERTIFICATE-----', { status: 200 }));
  vi.stubGlobal('fetch', fetchMock);
  saved = [];
  vi.stubGlobal(
    'URL',
    Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }),
  );
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    saved.push(this.download);
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('TrustCertificate', () => {
  it.each([
    ['trust-certificate-macos', 'macos', 'stem.mobileconfig'],
    ['trust-certificate-crt', 'crt', 'stem.crt'],
  ])('%s downloads format=%s as %s', async (testId, format, fileName) => {
    render(<TrustCertificate />);
    await userEvent.click(screen.getByTestId(testId));
    await waitFor(() => expect(saved).toEqual([fileName]));
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`${CERTIFICATE_ENDPOINT}?format=${format}`);
    expect(new Headers(init.headers).has('Authorization')).toBe(false);
    expect(screen.queryByTestId('trust-certificate-error')).toBeNull();
  });

  it('shows the refusal when Stem serves a certificate it did not generate', async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          code: 'precondition',
          message:
            'This Stem serves a certificate it did not generate, so there is nothing for this download to trust.',
          hint: 'Trust the authority that issued that certificate instead.',
          requestId: 'r1',
        }),
        { status: 422, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    render(<TrustCertificate />);
    await userEvent.click(screen.getByTestId('trust-certificate-crt'));
    expect(await screen.findByTestId('trust-certificate-error')).toHaveTextContent(
      'did not generate',
    );
    expect(saved).toEqual([]);
  });

  it('gives one sentence of steps for each operating system', () => {
    render(<TrustCertificate />);
    const trust = screen.getByTestId('trust-certificate');
    expect(trust).toHaveTextContent('System Settings > Privacy & Security > Profiles');
    expect(trust).toHaveTextContent('Trusted Root Certification Authorities');
    expect(trust).toHaveTextContent('Linux: import stem.crt');
  });
});
