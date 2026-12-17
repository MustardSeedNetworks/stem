/**
 * The theme a fresh profile opens in is the OS's (fleet decision 2026-09-15,
 * UI-STEM-4); only an explicit toggle overrides it.
 */
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { initThemeFromStorage, useTheme } from './useTheme';

function mockOsScheme(scheme: 'light' | 'dark'): { change: (next: 'light' | 'dark') => void } {
  const os = { scheme };
  const listeners = new Set<() => void>();
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      get matches() {
        return query === '(prefers-color-scheme: dark)' && os.scheme === 'dark';
      },
      media: query,
      addEventListener: (_: string, listener: () => void) => listeners.add(listener),
      removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
    })),
  );
  return {
    change: (next): void => {
      os.scheme = next;
      for (const listener of listeners) listener();
    },
  };
}

describe('useTheme', () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.classList.remove('dark');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it.each(['light', 'dark'] as const)(
    'follows an OS set to %s when nothing is stored',
    (scheme) => {
      mockOsScheme(scheme);

      initThemeFromStorage();
      const { result } = renderHook(() => useTheme());

      expect(result.current.theme).toBe('system');
      expect(result.current.effectiveTheme).toBe(scheme);
      expect(document.documentElement.classList.contains('dark')).toBe(scheme === 'dark');
    },
  );

  it('keeps an explicit choice over the OS, and persists it', () => {
    mockOsScheme('dark');
    const { result } = renderHook(() => useTheme());

    act(() => result.current.toggleTheme());

    expect(result.current.effectiveTheme).toBe('light');
    expect(window.localStorage.getItem('stem-theme')).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
  });

  it('restores a stored choice over the OS at boot', () => {
    mockOsScheme('light');
    window.localStorage.setItem('stem-theme', 'dark');

    initThemeFromStorage();
    const { result } = renderHook(() => useTheme());

    expect(result.current.theme).toBe('dark');
    expect(result.current.isDark).toBe(true);
    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });

  it('treats an unrecognised stored value as no choice', () => {
    mockOsScheme('light');
    window.localStorage.setItem('stem-theme', 'solarised');

    initThemeFromStorage();
    const { result } = renderHook(() => useTheme());

    expect(result.current.theme).toBe('system');
    expect(result.current.effectiveTheme).toBe('light');
  });

  it('follows an OS change while on system, and ignores it after an explicit choice', () => {
    const os = mockOsScheme('light');
    initThemeFromStorage();
    const { result } = renderHook(() => useTheme());

    act(() => os.change('dark'));
    expect(result.current.effectiveTheme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    act(() => result.current.setTheme('light'));
    act(() => os.change('dark'));
    expect(result.current.effectiveTheme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
  });

  it('falls back to the OS when storage cannot be read, and still applies a choice it cannot save', () => {
    mockOsScheme('dark');
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('storage disabled');
      },
      setItem: () => {
        throw new Error('quota exceeded');
      },
    });

    initThemeFromStorage();
    const { result } = renderHook(() => useTheme());
    expect(result.current.theme).toBe('system');
    expect(result.current.effectiveTheme).toBe('dark');

    act(() => result.current.setTheme('light'));
    expect(result.current.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(warn).toHaveBeenCalledTimes(2);
  });

  it('defaults to dark where the OS preference cannot be queried', () => {
    vi.stubGlobal('matchMedia', undefined);
    initThemeFromStorage();
    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });
});
