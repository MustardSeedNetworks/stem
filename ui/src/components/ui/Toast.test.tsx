/**
 * The queue is ui-shared's and tested there; stem owns the labels, so these
 * check they follow the language, and that a raised toast passes axe.
 */
import { expectNoAxeViolations } from '@mustardseednetworks/ui-shared/test/a11y';
import { useToast } from '@mustardseednetworks/ui-shared/toastContext';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import i18n from '../../i18n';
import { ToastProvider } from './Toast';

function Trigger() {
  const { addToast } = useToast();
  return (
    <button type="button" onClick={() => addToast({ message: 'Start failed', type: 'error' })}>
      fire
    </button>
  );
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
});

describe('ToastProvider', () => {
  it('names the region and the dismiss button, and passes axe', async () => {
    const user = userEvent.setup();
    const { container } = render(
      <ToastProvider>
        <Trigger />
      </ToastProvider>,
    );

    await user.click(screen.getByRole('button', { name: 'fire' }));

    expect(screen.getByRole('region', { name: 'Notifications' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Dismiss alert' }));
    expect(screen.queryByTestId('toast')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'fire' }));
    await expectNoAxeViolations(container);
  });

  it('labels the region in Spanish under es', async () => {
    await i18n.changeLanguage('es');
    render(
      <ToastProvider>
        <Trigger />
      </ToastProvider>,
    );
    expect(screen.getByRole('region', { name: 'Notificaciones' })).toBeInTheDocument();
  });
});
