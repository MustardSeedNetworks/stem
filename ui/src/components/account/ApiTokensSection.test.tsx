/**
 * API tokens in Settings: created with the password, shown once, revoked after
 * a confirmation, and refused without a Pro licence.
 */
import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import type { ApiToken } from '../../lib/apiTokens';
import { createQueryClient } from '../../lib/queryClient';
import { ApiTokensSection } from './ApiTokensSection';

const SECRET = `stem_pat_${'ab12'.repeat(16)}`;

const { state } = vi.hoisted(() => ({
  state: {
    licensed: true,
    tokens: [] as unknown[],
    limit: 50,
    posted: [] as { headers: Headers; body: Record<string, unknown> }[],
    failDelete: false,
  },
}));

vi.mock('../../contexts/LicenseContext', () => ({
  useLicense: () => ({ hasFeature: () => state.licensed, loading: false }),
}));

vi.mock('../../stores/auth-store', () => ({
  authFetch: (input: string, init: RequestInit = {}): Promise<Response> => {
    const body = init.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
    if (input === '/api/v1/auth/step-up') {
      return Promise.resolve(
        body.password === 'right'
          ? Response.json({ token: 'grant', expiresAt: '2030-01-01T00:00:00Z' })
          : Response.json(
              { code: 'permission_denied', message: 'That password is not correct.' },
              { status: 403 },
            ),
      );
    }
    if (init.method === 'POST') {
      state.posted.push({ headers: new Headers(init.headers), body });
      const created = {
        id: 'new',
        hint: 'stem_pat_ab12',
        createdAt: '2026-12-22T12:00:00Z',
        ...body,
      };
      state.tokens = [created, ...state.tokens];
      return Promise.resolve(Response.json({ ...created, secret: SECRET }, { status: 201 }));
    }
    if (init.method === 'DELETE') {
      if (state.failDelete) {
        return Promise.resolve(
          Response.json({ code: 'internal', message: 'It could not be saved.' }, { status: 500 }),
        );
      }
      state.tokens = state.tokens.filter((t) => !input.endsWith(`/${(t as ApiToken).id}`));
      return Promise.resolve(new Response(null, { status: 204 }));
    }
    return Promise.resolve(Response.json({ tokens: state.tokens, limit: state.limit }));
  },
}));

const existing: ApiToken = {
  id: 't1',
  name: 'nightly',
  scope: 'run',
  hint: 'stem_pat_9f3c',
  createdAt: '2026-12-01T00:00:00Z',
  expiresAt: '2026-12-02T00:00:00Z',
};

function renderSection(): void {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ApiTokensSection />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  Object.assign(state, {
    licensed: true,
    tokens: [existing],
    limit: 50,
    posted: [],
    failDelete: false,
  });
});

afterEach(async () => {
  cleanup();
  await i18n.changeLanguage('en');
});

describe('ApiTokensSection', () => {
  it('lists a token by its name, scope, start and state', async () => {
    renderSection();
    const row = await screen.findByTestId('token-row-t1');
    expect(row).toHaveTextContent('nightly');
    expect(row).toHaveTextContent('Run tests');
    expect(row).toHaveTextContent('stem_pat_9f3c…');
    expect(row).toHaveTextContent('Expired');
    expect(row).toHaveTextContent('Created');
    expect(row).toHaveTextContent('Expires');
    expect(row).toHaveTextContent('Never used');
  });

  it('lets only a token that just reads last forever', async () => {
    renderSection();
    await screen.findByTestId('token-row-t1');
    await userEvent.click(screen.getByTestId('token-create'));
    const expiry = screen.getByTestId('token-expiry');
    await userEvent.selectOptions(expiry, 'never');
    expect(expiry).toHaveValue('never');
    await userEvent.click(screen.getByTestId('token-scope-run'));
    expect(expiry).toHaveValue('90');
    expect(within(expiry).queryByRole('option', { name: 'Never expires' })).toBeNull();
    expect(screen.getByText('A token that can start runs always expires.')).toBeVisible();
  });

  it('creates a token with the password and shows it once', async () => {
    renderSection();
    await screen.findByTestId('token-row-t1');
    await userEvent.click(screen.getByTestId('token-create'));
    expect(screen.getByTestId('create-token-confirm')).toBeDisabled();
    await userEvent.type(screen.getByTestId('token-name'), 'ci');
    await userEvent.type(screen.getByTestId('token-password'), 'right');
    await userEvent.click(screen.getByTestId('create-token-confirm'));

    expect(await screen.findByTestId('token-secret')).toHaveTextContent(SECRET);
    const [sent] = state.posted;
    expect(sent?.headers.get('X-Stem-Step-Up')).toBe('grant');
    expect(sent?.body).toMatchObject({ name: 'ci', scope: 'read' });
    const days = (Date.parse(String(sent?.body.expiresAt)) - Date.now()) / 86_400_000;
    expect(days).toBeGreaterThan(89.9);
    expect(days).toBeLessThanOrEqual(90);

    // Escape must not lose the only sight of it.
    await userEvent.keyboard('{Escape}');
    expect(screen.getByTestId('token-secret')).toBeVisible();

    // Nor may a copy the browser refused look like one that worked.
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn(() => Promise.reject(new Error('denied'))) },
      configurable: true,
    });
    await userEvent.click(screen.getByTestId('token-copy'));
    await waitFor(() => expect(screen.getByTestId('token-copy')).toHaveTextContent('Copy failed'));
    await userEvent.click(screen.getByTestId('token-done'));
    expect(screen.queryByText(SECRET)).toBeNull();
    expect(await screen.findByTestId('token-row-new')).toBeVisible();
  });

  it('sends no expiry for a token that never expires', async () => {
    renderSection();
    await screen.findByTestId('token-row-t1');
    await userEvent.click(screen.getByTestId('token-create'));
    await userEvent.type(screen.getByTestId('token-name'), 'ci');
    await userEvent.selectOptions(screen.getByTestId('token-expiry'), 'never');
    await userEvent.type(screen.getByTestId('token-password'), 'right');
    await userEvent.click(screen.getByTestId('create-token-confirm'));

    await screen.findByTestId('token-secret');
    expect(state.posted[0]?.body).toEqual({ name: 'ci', scope: 'read' });
  });

  it('keeps the form and creates nothing on a wrong password', async () => {
    renderSection();
    await screen.findByTestId('token-row-t1');
    await userEvent.click(screen.getByTestId('token-create'));
    await userEvent.type(screen.getByTestId('token-name'), 'ci');
    await userEvent.type(screen.getByTestId('token-password'), 'wrong');
    await userEvent.click(screen.getByTestId('create-token-confirm'));

    expect(await screen.findByTestId('create-token-error')).toHaveTextContent(
      'That password is not correct.',
    );
    expect(screen.getByTestId('token-name')).toHaveValue('ci');
    expect(screen.getByTestId('token-password')).toHaveValue('');
    expect(state.posted).toHaveLength(0);
  });

  it('revokes only after a confirmation', async () => {
    renderSection();
    await userEvent.click(await screen.findByTestId('token-revoke-t1'));
    const dialog = screen.getByRole('dialog', { name: 'Revoke nightly?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(state.tokens).toHaveLength(1);

    await userEvent.click(screen.getByTestId('token-revoke-t1'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke' }),
    );
    expect(await screen.findByText('There are no API tokens.')).toBeVisible();
  });

  it('says when a token could not be revoked, and keeps showing it', async () => {
    state.failDelete = true;
    renderSection();
    await userEvent.click(await screen.findByTestId('token-revoke-t1'));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke' }),
    );
    await waitFor(() =>
      expect(screen.getByTestId('tokens-error')).toHaveTextContent('It could not be saved.'),
    );
    expect(screen.getByTestId('token-row-t1')).toBeVisible();
  });

  it('without a Pro licence offers revoking but not creating', async () => {
    state.licensed = false;
    renderSection();
    expect(await screen.findByTestId('token-revoke-t1')).toBeEnabled();
    expect(screen.getByTestId('token-create')).toBeDisabled();
    expect(screen.getByTestId('tokens-need-pro')).toBeVisible();
  });

  it('offers no more once the store is full', async () => {
    state.limit = 1;
    renderSection();
    await screen.findByTestId('token-row-t1');
    expect(screen.getByTestId('token-create')).toBeDisabled();
    expect(screen.getByText(/at most 1 token\./)).toBeVisible();
  });

  it('reads in Spanish', async () => {
    await i18n.changeLanguage('es');
    renderSection();
    const row = await screen.findByTestId('token-row-t1');
    expect(row).toHaveTextContent('Ejecutar pruebas');
    expect(row).toHaveTextContent('Sin usar');
    expect(screen.getByTestId('settings-api-tokens')).toHaveTextContent('Tokens de API');
  });
});
