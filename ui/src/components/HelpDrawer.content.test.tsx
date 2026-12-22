import { cleanup, fireEvent, render, renderHook, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { getGlossary } from '../data/help/glossary';
import { tests } from '../data/help/tests';
import i18n from '../i18n';
import { usePages } from '../pageRegistry';
import { HelpDrawer } from './HelpDrawer';

vi.mock('@mustardseednetworks/ui-shared/useBuildVersion', () => ({
  useBuildVersion: () => ({
    version: 'v0.24.120',
    commit: 'test',
    buildTime: '2026-09-15',
    uiBuildHash: 'test',
  }),
}));

afterEach(async () => {
  cleanup();
  await i18n.changeLanguage('en');
});

describe('help content coverage', () => {
  it.each(['en', 'es'])('explains every routed page name in %s', async (language) => {
    await i18n.changeLanguage(language);
    const terms = getGlossary(i18n.getFixedT(language, 'help')).map((entry) =>
      entry.term.toLowerCase(),
    );
    const pages = renderHook(usePages).result.current;
    for (const page of pages) expect(terms).toContain(page.label.toLowerCase());
  });

  it.each([
    ['en', 'Simple'],
    ['es', 'Sencillo'],
  ] as const)(
    'names the mode choice by its visible label, simple by default (%s)',
    async (language, visible) => {
      await i18n.changeLanguage(language);
      render(<HelpDrawer isOpen onClose={() => {}} />);
      expect(screen.getByRole('radio', { name: visible })).toBeChecked();
    },
  );

  it('renders Spanish usage and lets related tests open their actual details', async () => {
    await i18n.changeLanguage('es');
    render(<HelpDrawer isOpen onClose={() => {}} initialTestId="rfc2544_throughput" />);
    expect(screen.getByText(/Validar equipos antes de instalarlos/)).toBeVisible();
    expect(screen.getByRole('searchbox')).toHaveFocus();
    expect(screen.getByTestId('help-standard-link')).toHaveAttribute(
      'href',
      'https://www.rfc-editor.org/rfc/rfc2544.html',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Latency Test' }));
    expect(screen.getByRole('heading', { name: 'Latency Test' })).toBeVisible();
  });

  it('searches Spanish glossary definitions instead of the old English corpus', async () => {
    await i18n.changeLanguage('es');
    render(<HelpDrawer isOpen onClose={() => {}} initialTab="glossary" />);
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'comprometida' } });
    expect(screen.getByText('Tasa de información comprometida')).toBeVisible();
    expect(screen.queryByText('Committed Information Rate')).not.toBeInTheDocument();
  });

  it('has an HTTPS source and valid related test destinations for every test', () => {
    expect(Object.values(tests)).toHaveLength(21);
    for (const test of Object.values(tests)) {
      const sources = test.seeAlso.filter((reference) => reference.startsWith('https://'));
      expect(sources.length, test.id).toBeGreaterThan(0);
      for (const reference of test.seeAlso) {
        if (reference.startsWith('https://')) expect(new URL(reference).protocol).toBe('https:');
        else expect(tests[reference], `${test.id}: ${reference}`).toBeDefined();
      }
    }
  });

  it('opens a test from the list, and shows its technical text on request', () => {
    const test = tests.rfc2544_throughput;
    render(<HelpDrawer isOpen onClose={() => {}} initialTab="tests" />);
    fireEvent.click(screen.getByRole('radio', { name: 'Technical' }));
    expect(screen.getByRole('radio', { name: 'Technical' })).toBeChecked();

    fireEvent.click(
      within(screen.getByTestId('help-drawer-tests')).getByRole('button', {
        name: new RegExp(`^${test.name}`),
      }),
    );
    expect(screen.getByRole('heading', { name: test.name })).toBeVisible();

    fireEvent.click(screen.getByTestId('help-back-to-tests'));
    expect(screen.getByTestId('help-drawer-tests')).toBeVisible();
  });
});
