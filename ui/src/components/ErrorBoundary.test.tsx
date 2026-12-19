import { expectNoAxeViolations } from '@mustardseednetworks/ui-shared/test/a11y';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ErrorBoundary } from './ErrorBoundary';

function Broken(): never {
  throw new Error('render failed');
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
