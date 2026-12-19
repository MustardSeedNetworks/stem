import { setSystemColorScheme } from '@mustardseednetworks/ui-shared/test/browserStubs';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { AppearanceSection } from './AppearanceSection';

beforeEach(() => {
  setSystemColorScheme('light');
});

afterEach(() => {
  cleanup();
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
