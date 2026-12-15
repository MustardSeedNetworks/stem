/**
 * HeaderInterfaceSelector.test.tsx — every interface is listed; one Stem is
 * not approved to use is labelled so, and choosing it asks for the
 * administrator's password, approves it with a step-up token and only then
 * selects it (D-STEM-95).
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { invalidateCsrfToken } from '../lib/csrf';
import { STEP_UP_HEADER } from '../lib/stepUp';
import { useAuthStore } from '../stores/auth-store';
import type { InterfaceInfo } from '../types/api';
import { HeaderInterfaceSelector } from './HeaderInterfaceSelector';

function iface(name: string, approved: boolean): InterfaceInfo {
  return {
    name,
    mac: '02:00:00:00:00:01',
    speed: 1000,
    duplex: 'full',
    state: 'up',
    driver: 'test',
    physical: true,
    xdp: false,
    score: 10,
    mtu: 1500,
    ipv4: '192.0.2.1',
    ipv6: '',
    usable: true,
    approved,
  };
}

const INTERFACES = [iface('eth0', true), iface('eth1', false)];

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;

function daemon(stepUp: () => Response): void {
  fetchMock.mockImplementation(async (url: string) => {
    switch (url) {
      case '/api/v1/auth/csrf-token':
        return jsonResponse({ token: 'csrf' });
      case '/api/v1/auth/step-up':
        return stepUp();
      case '/api/v1/interfaces/approvals':
        return jsonResponse({ name: 'eth1', outcome: 'added' });
      default:
        return jsonResponse({});
    }
  });
}

function calls(url: string): RequestInit[] {
  return fetchMock.mock.calls.filter(([u]) => u === url).map(([, init]) => init as RequestInit);
}

function renderSelector(): { select: ReturnType<typeof vi.fn>; refresh: ReturnType<typeof vi.fn> } {
  const select = vi.fn();
  const refresh = vi.fn();
  render(
    <HeaderInterfaceSelector
      interfaces={INTERFACES}
      selectedInterface="eth0"
      onSelectInterface={select}
      onRefresh={refresh}
    />,
  );
  return { select, refresh };
}

async function choose(name: string): Promise<void> {
  await userEvent.setup().selectOptions(screen.getByRole('combobox'), name);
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
});

describe('HeaderInterfaceSelector approval', () => {
  it('labels only the unapproved interface', () => {
    renderSelector();
    expect(screen.getByRole('option', { name: /eth0/ })).not.toHaveTextContent('approval');
    expect(screen.getByRole('option', { name: /eth1/ })).toHaveTextContent(
      'needs administrator approval',
    );
  });

  it('selects an approved interface at once', async () => {
    const { select } = renderSelector();
    await choose('eth0');
    expect(select).toHaveBeenCalledWith('eth0');
    expect(screen.queryByTestId('approve-interface-dialog')).not.toBeInTheDocument();
  });

  it('approves an unapproved interface with the password, then selects it', async () => {
    daemon(() => jsonResponse({ token: 'grant-1', expiresAt: '2026-12-15T10:05:00Z' }));
    const { select, refresh } = renderSelector();
    await choose('eth1');
    expect(select).not.toHaveBeenCalled();

    const user = userEvent.setup();
    await user.type(screen.getByTestId('approve-interface-password'), 'admin-password');
    await user.click(screen.getByTestId('approve-interface-confirm'));

    await waitFor(() => expect(select).toHaveBeenCalledWith('eth1'));
    expect(refresh).toHaveBeenCalledOnce();
    const approval = calls('/api/v1/interfaces/approvals');
    expect(approval).toHaveLength(1);
    expect(JSON.parse(String(approval[0]?.body))).toEqual({ name: 'eth1' });
    expect(new Headers(approval[0]?.headers).get(STEP_UP_HEADER)).toBe('grant-1');
    await waitFor(() =>
      expect(screen.queryByTestId('approve-interface-dialog')).not.toBeInTheDocument(),
    );
  });

  it('a wrong password stays on the dialog and selects nothing', async () => {
    daemon(() =>
      jsonResponse(
        { code: 'permission_denied', message: 'That password is not correct.', field: 'password' },
        403,
      ),
    );
    const { select } = renderSelector();
    await choose('eth1');
    const user = userEvent.setup();
    await user.type(screen.getByTestId('approve-interface-password'), 'wrong');
    await user.click(screen.getByTestId('approve-interface-confirm'));

    expect(await screen.findByTestId('approve-interface-error')).toHaveTextContent(
      'That password is not correct.',
    );
    expect(calls('/api/v1/interfaces/approvals')).toHaveLength(0);
    expect(select).not.toHaveBeenCalled();
  });

  it('Cancel closes the dialog without approving or selecting', async () => {
    daemon(() => jsonResponse({}));
    const { select } = renderSelector();
    await choose('eth1');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() =>
      expect(screen.queryByTestId('approve-interface-dialog')).not.toBeInTheDocument(),
    );
    expect(calls('/api/v1/auth/step-up')).toHaveLength(0);
    expect(select).not.toHaveBeenCalled();
  });
});
