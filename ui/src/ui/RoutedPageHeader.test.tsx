import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RoutedPageHeader } from './RoutedPageHeader';

afterEach(cleanup);

type Props = Parameters<typeof RoutedPageHeader>[0];

function header(props: Props): ReactElement {
  return (
    <MemoryRouter>
      <RoutedPageHeader {...props} />
    </MemoryRouter>
  );
}

const trail = (): string[] =>
  within(screen.getByRole('navigation', { name: 'Breadcrumb' }))
    .getAllByRole('listitem')
    .map((item) => item.textContent ?? '');

describe('RoutedPageHeader', () => {
  it('trails product, section and page, with the product linking home', () => {
    render(header({ kicker: 'Benchmark', title: 'RFC 2544', section: 'tests' }));

    expect(trail()).toEqual(['Stem', 'Tests', 'RFC 2544']);
    expect(screen.getByRole('link', { name: 'Stem' })).toHaveAttribute('href', '/');
    expect(screen.getByRole('heading', { level: 1, name: 'RFC 2544' })).toBeVisible();
  });

  it('leaves the section out for a page outside any nav group', () => {
    render(header({ kicker: 'Results', title: 'History' }));
    expect(trail()).toEqual(['Stem', 'History']);
  });

  it('shows the subtitle and actions only when given', () => {
    const { rerender } = render(header({ kicker: 'Results', title: 'History' }));
    expect(screen.queryByText('Every completed run')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Export' })).toBeNull();

    rerender(
      header({
        kicker: 'Results',
        title: 'History',
        subtitle: 'Every completed run',
        actions: <button type="button">Export</button>,
      }),
    );
    expect(screen.getByText('Every completed run')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Export' })).toBeVisible();
  });

  it('offers page help named for the page only when the page has help', () => {
    const onHelp = vi.fn<() => void>();
    const { rerender } = render(header({ kicker: 'Results', title: 'History' }));
    expect(screen.queryByRole('button', { name: /Open help/ })).toBeNull();

    rerender(header({ kicker: 'Results', title: 'History', onHelp }));
    fireEvent.click(screen.getByRole('button', { name: 'Open help for History' }));
    expect(onHelp).toHaveBeenCalledOnce();

    rerender(
      header({
        kicker: 'Benchmark',
        title: 'RFC 2544',
        section: 'tests',
        onHelp,
      }),
    );
    expect(screen.getByRole('button', { name: 'Open help for RFC 2544' })).toBeVisible();
    expect(trail()).toEqual(['Stem', 'Tests', 'RFC 2544']);
  });
});
