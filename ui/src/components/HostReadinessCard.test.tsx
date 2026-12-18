import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { useAuthStore } from '../stores/auth-store';
import type { HostReadiness } from '../types/api';
import { HOST_READINESS_ENDPOINT, HostReadinessCard } from './HostReadinessCard';

function serve(status: number, body: unknown): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (url) => {
    if (url !== HOST_READINESS_ENDPOINT) {
      throw new Error(`unexpected request to ${String(url)}`);
    }
    return new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    });
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useAuthStore.setState({ isAuthenticated: true });
});

afterEach(() => {
  vi.restoreAllMocks();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('HostReadinessCard', () => {
  it('says so when nothing limits latency', async () => {
    serve(200, { items: [] } satisfies HostReadiness);
    render(<HostReadinessCard />);
    expect(await screen.findByTestId('host-readiness-ready')).toHaveTextContent(
      'Nothing on this host limits latency.',
    );
  });

  it('lists each item with its interface and the daemon’s sentence', async () => {
    serve(200, {
      items: [
        { id: 'power_saving', microseconds: 85, detail: 'Power saving adds about 85 µs.' },
        {
          id: 'interrupt_coalescing',
          interface: 'eth1',
          microseconds: 112,
          detail: 'eth1 holds received frames for up to 112 µs.',
        },
      ],
    } satisfies HostReadiness);
    render(<HostReadinessCard />);

    expect(await screen.findByTestId('host-readiness-power_saving')).toHaveTextContent(
      'CPU power savingPower saving adds about 85 µs.',
    );
    expect(screen.getByTestId('host-readiness-interrupt_coalescing')).toHaveTextContent(
      'Interrupt coalescing (eth1)',
    );
    expect(screen.queryByTestId('host-readiness-ready')).not.toBeInTheDocument();
  });

  it('shows the refusal when the daemon cannot answer', async () => {
    serve(500, { error: 'internal', message: 'approvals unreadable' });
    render(<HostReadinessCard />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByTestId('host-readiness-ready')).not.toBeInTheDocument();
  });
});
