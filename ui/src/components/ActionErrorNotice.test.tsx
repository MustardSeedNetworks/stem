import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import { failureFromResponse } from '../lib/apiError';
import { ActionErrorNotice } from './ActionErrorNotice';

describe('ActionErrorNotice', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('en');
  });

  it('words a refusal again when the language changes while it is shown', async () => {
    const error = await failureFromResponse(
      new Response(
        JSON.stringify({
          code: 'permission_denied',
          message: 'That password is not correct.',
          requestId: 'r1',
          text: { code: 'step_up_password', values: { attempts: 5, minutes: 15 } },
        }),
        { status: 403 },
      ),
    );
    render(<ActionErrorNotice error={error} wrapperTestId="notice" />);
    expect(screen.getByTestId('notice')).toHaveTextContent('password is not correct');

    await act(() => i18n.changeLanguage('es'));
    expect(screen.getByTestId('notice')).toHaveTextContent('Esa contraseña no es correcta.');
    expect(screen.getByTestId('notice')).not.toHaveTextContent('password is not correct');
  });
});
