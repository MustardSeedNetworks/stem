/**
 * The page says where its history lives and how much of it is kept, in both
 * languages: on this Stem, for every browser, up to the daemon's own limit.
 */
import { cleanup, renderHook, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { usePages } from '../pageRegistry';
import { HistoryPage } from './HistoryPage';
import { FakeRunHistory, RUN_LIMIT, renderWithQueries, storedRun } from './runHistoryHarness';

const daemon = new FakeRunHistory([storedRun({ id: 'one', testType: 'rfc2544_throughput' })]);

vi.mock('../stores/auth-store', async (original) => ({
  ...(await original<object>()),
  authFetch: (input: string, init?: RequestInit) => daemon.fetch(input, init),
}));

afterEach(async () => {
  cleanup();
  await i18n.changeLanguage('en');
});

describe('HistoryPage — says the history belongs to this Stem and is capped', () => {
  it.each([
    ['en', 'Results', 'the same in every browser', 'Kept by this Stem'],
    ['es', 'Resultados', 'las mismas en todos los navegadores', 'Guardado en este Stem'],
  ])('in %s', async (language, label, description, scope) => {
    await i18n.changeLanguage(language);

    // The page heading comes from the route table, not from HistoryPage.
    const { result } = renderHook(() => usePages());
    const page = result.current.find((p) => p.path === '/results');
    expect(page?.label).toBe(label);
    expect(page?.description).toContain(description);

    renderWithQueries(<HistoryPage />);
    const shown = await screen.findByTestId('history-scope');
    expect(shown).toHaveTextContent(scope);
    expect(shown).toHaveTextContent(String(RUN_LIMIT));
  });
});
