import { renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { tests } from '../data/help/tests';
import i18n from '../i18n';
import { useTestName } from './useTestName';

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('useTestName', () => {
  it.each(['en', 'es'])('names every test there is in %s', async (language) => {
    await i18n.changeLanguage(language);
    const { result } = renderHook(() => useTestName());
    const names = Object.keys(tests).map((id) => result.current(id));
    names.forEach((name, i) => {
      expect(name).not.toBe(Object.keys(tests)[i]);
      expect(name).not.toContain('tests.');
    });
    expect(new Set(names).size).toBe(names.length);
  });

  it('leaves the type of a test it does not know', () => {
    const { result } = renderHook(() => useTestName());
    expect(result.current('tsn_timing')).toBe('tsn_timing');
  });
});
