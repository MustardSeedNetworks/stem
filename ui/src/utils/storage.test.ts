import { afterEach, describe, expect, it, vi } from 'vitest';
import { safeGetItem, safeSetItem } from './storage';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.clear();
});

describe('safeGetItem and safeSetItem', () => {
  it('round-trips a value', () => {
    expect(safeSetItem('k', 'v')).toBe(true);
    expect(safeGetItem('k')).toBe('v');
  });

  it('returns null for a key that was never set', () => {
    expect(safeGetItem('missing')).toBeNull();
  });

  it('reports a refused read as null instead of throwing', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('blocked', 'SecurityError');
      },
    });
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(safeGetItem('k')).toBeNull();
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it('reports a refused write as false instead of throwing', () => {
    vi.stubGlobal('localStorage', {
      setItem: () => {
        throw new DOMException('full', 'QuotaExceededError');
      },
    });
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(safeSetItem('k', 'v')).toBe(false);
    expect(warn).toHaveBeenCalledTimes(1);
  });
});
