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

  // The refusal that a Free install meets first. The rest of it differs by what it has instead.
  it.each([
    {
      code: 'test_needs_pro',
      values: { test: 'rfc2544' },
      en: ['The rfc2544 test needs a Pro license', 'does not have one', 'Activate a Pro key'],
      es: ['La prueba rfc2544 necesita una licencia Pro', 'no la tiene', 'Active una clave Pro'],
    },
    {
      code: 'test_needs_pro_trial',
      values: { test: 'y1564' },
      en: ['The y1564 test needs a Pro license', 'does not have one', 'Start a 14-day Pro trial'],
      es: [
        'La prueba y1564 necesita una licencia Pro',
        'no la tiene',
        'Inicie una prueba Pro de 14 días',
      ],
    },
    {
      code: 'test_needs_pro_expired',
      values: { test: 'mef', date: '2027-01-02' },
      en: ['The mef test needs a Pro license', 'expired on 2027-01-02', 'enter the new key'],
      es: [
        'La prueba mef necesita una licencia Pro',
        'venció el 2027-01-02',
        'introduzca la clave nueva',
      ],
    },
  ])('says in both languages that a test needs Pro ($code)', async ({ code, values, en, es }) => {
    const error = await failureFromResponse(
      new Response(
        JSON.stringify({
          code: 'precondition',
          message: "the daemon's own words",
          requestId: 'r1',
          text: { code, values },
        }),
        { status: 422 },
      ),
    );
    render(<ActionErrorNotice error={error} wrapperTestId="notice" />);
    const notice = screen.getByTestId('notice');
    for (const [language, sentences] of [
      ['en', en],
      ['es', es],
    ] as const) {
      await act(() => i18n.changeLanguage(language));
      for (const sentence of [...sentences, 'stem license --activate <KEY>']) {
        expect(notice).toHaveTextContent(sentence);
      }
      expect(notice).not.toHaveTextContent("the daemon's own words");
      expect(notice).not.toHaveTextContent('{{');
    }
  });
});
