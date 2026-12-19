/**
 * The store's behaviour is ui-shared's and tested there. What stem owns is
 * the key a choice is kept under, the pre-mount apply, and where a refusal
 * is reported.
 */
import { setSystemColorScheme } from '@mustardseednetworks/ui-shared/test/browserStubs';
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { themeStore, useTheme } from './useTheme';

describe('useTheme', () => {
  beforeEach(() => {
    setSystemColorScheme('light');
    document.documentElement.classList.remove('dark');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('keeps a choice under stem-theme', () => {
    const { result } = renderHook(() => useTheme());

    act(() => result.current.setTheme('dark'));

    expect(window.localStorage.getItem('stem-theme')).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });

  it('applies the stored choice before React mounts', () => {
    window.localStorage.setItem('stem-theme', 'dark');

    themeStore.applyStoredTheme();

    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });

  it('reports a refused write through the logger and keeps the choice for the page', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.stubGlobal('localStorage', {
      getItem: () => null,
      setItem: () => {
        throw new DOMException('full', 'QuotaExceededError');
      },
    });
    const { result } = renderHook(() => useTheme());

    act(() => result.current.setTheme('dark'));

    expect(result.current.theme).toBe('dark');
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0]?.[1]).toMatchObject({
      message: 'Theme write refused',
      component: 'useTheme',
    });
  });
});
