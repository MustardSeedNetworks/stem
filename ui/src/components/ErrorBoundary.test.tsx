import { PageLoadError } from '@mustardseednetworks/ui-shared/lazyPage';
import { expectNoAxeViolations } from '@mustardseednetworks/ui-shared/test/a11y';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ErrorBoundary, PageErrorBoundary } from './ErrorBoundary';

function Broken(): never {
  throw new Error('render failed');
}

function Gone(): never {
  throw new PageLoadError(new TypeError('Failed to fetch dynamically imported module'));
}

describe('ErrorBoundary', () => {
  it('shows the translated fallback, logs the error, and passes axe', async () => {
    // React reports the caught error, and stem's logger records it.
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    const { container } = render(
      <ErrorBoundary>
        <Broken />
      </ErrorBoundary>,
    );

    const fallback = screen.getByTestId('error-boundary-fallback');
    expect(fallback).toHaveTextContent('Something went wrong');
    expect(screen.getByRole('button', { name: 'Reload Page' })).toBeInTheDocument();
    expect(logged).toHaveBeenCalledWith(
      '[STEM Error]',
      expect.objectContaining({ message: 'render failed', component: 'ErrorBoundary' }),
    );
    await expectNoAxeViolations(container);
  });
});

describe('PageErrorBoundary', () => {
  it('says Stem was updated when the page file is gone, and passes axe', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const { container } = render(
      <PageErrorBoundary>
        <Gone />
      </PageErrorBoundary>,
    );
    expect(screen.getByTestId('page-load-error')).toHaveTextContent('Stem was updated');
    expect(screen.getByRole('button', { name: 'Reload Page' })).toBeInTheDocument();
    await expectNoAxeViolations(container);
  });

  it('keeps any other failure to the page, with a retry', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(
      <PageErrorBoundary>
        <Broken />
      </PageErrorBoundary>,
    );
    expect(screen.getByTestId('page-error-boundary-fallback')).toHaveTextContent(
      'This page failed to load',
    );
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});
