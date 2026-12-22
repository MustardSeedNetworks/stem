import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import { useModuleLabel } from './useModuleLabel';

describe('useModuleLabel', () => {
  afterEach(async () => {
    // Unmount first: resetting the locale under a mounted hook re-renders it outside act().
    cleanup();
    await i18n.changeLanguage('en');
  });

  it.each([
    ['benchmark', 'Throughput (RFC 2544)'],
    ['servicetest', 'Service activation (Y.1564)'],
    ['trafficgen', 'Traffic generator'],
    ['measure', 'OAM (Y.1731)'],
    ['certify', 'Compliance (RFC 2889 / 6349 / TSN)'],
    ['reflector', 'Reflector'],
    ['orchestrator', 'orchestrator'],
    ['benchmark, measure', 'Throughput (RFC 2544), OAM (Y.1731)'],
  ])('names module %s as the rail does', async (id, want) => {
    await i18n.changeLanguage('en');
    const { result } = renderHook(() => useModuleLabel());
    expect(result.current(id)).toBe(want);
  });

  it('follows the locale', async () => {
    await i18n.changeLanguage('es');
    const { result } = renderHook(() => useModuleLabel());
    expect(result.current('trafficgen')).toBe('Generador de tráfico');
  });
});
