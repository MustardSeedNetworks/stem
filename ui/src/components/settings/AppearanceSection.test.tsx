import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { initThemeFromStorage } from '../../hooks/useTheme';
import { AppearanceSection } from './AppearanceSection';

beforeEach(() => {
  window.localStorage.clear();
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
  initThemeFromStorage();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  document.documentElement.classList.remove('dark');
});

describe('AppearanceSection', () => {
  it('follows the OS until a theme is chosen', () => {
    render(<AppearanceSection />);
    expect(screen.getByRole('radio', { name: 'System' })).toBeChecked();
  });

  it('applies and remembers the chosen theme, and can return to the OS', () => {
    render(<AppearanceSection />);

    fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    expect(screen.getByRole('radio', { name: 'Dark' })).toBeChecked();
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(window.localStorage.getItem('stem-theme')).toBe('dark');

    fireEvent.click(screen.getByRole('radio', { name: 'System' }));
    expect(screen.getByRole('radio', { name: 'System' })).toBeChecked();
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(window.localStorage.getItem('stem-theme')).toBe('system');
  });
});
