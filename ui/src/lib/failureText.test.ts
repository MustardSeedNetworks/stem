import { afterEach, describe, expect, it } from 'vitest';
import stored from '../../../internal/i18n/testdata/stored_reasons.json';
import i18n from '../i18n';
import { failureText } from './failureText';

// The reports are held to the same sentences in reasons_test.go.
describe('a stored reason', () => {
  afterEach(() => i18n.changeLanguage('en'));

  it.each(stored)('$why.code reads as it does in a report', async ({ why, en, es }) => {
    for (const [language, want] of [
      ['en', en],
      ['es', es],
    ] as const) {
      await i18n.changeLanguage(language);
      expect(failureText(undefined, {}, why).message).toBe(want);
    }
  });
});

describe('a refusal in the result of a campaign', () => {
  afterEach(() => i18n.changeLanguage('en'));

  it('is worded in the language of the page', async () => {
    await i18n.changeLanguage('es');
    const refusal = { code: 'address_own', values: { address: '192.0.2.10' } };
    expect(failureText(refusal, { message: 'In English.' }).message).toBe(
      '192.0.2.10 es la dirección propia de este Stem.',
    );
  });
});
