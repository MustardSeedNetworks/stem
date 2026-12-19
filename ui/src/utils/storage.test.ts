/**
 * The never-throw behaviour is ui-shared's and tested there; stem owns where
 * a refusal is reported.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { safeGetItem, safeSetItem } from './storage';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('safeGetItem and safeSetItem', () => {
  it('reports a refused read and write through the logger', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('blocked', 'SecurityError');
      },
      setItem: () => {
        throw new DOMException('full', 'QuotaExceededError');
      },
    });

    expect(safeGetItem('k')).toBeNull();
    expect(safeSetItem('k', 'v')).toBe(false);

    expect(warn.mock.calls.map(([, context]) => context)).toMatchObject([
      { message: 'localStorage read refused', component: 'storage', additionalData: { key: 'k' } },
      { message: 'localStorage write refused', component: 'storage', additionalData: { key: 'k' } },
    ]);
  });
});
