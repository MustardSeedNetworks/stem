/**
 * The rail per role, and its parity with the page registry.
 *
 * A stem runs in one role at a time, and the rail offers only that role's
 * pages: a Reflector stem has no test to run, and a Test Master has no
 * reflector to drive. Between the two rails every routable page is offered,
 * and no rail entry points at a route that does not exist.
 */

import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { StemRole } from './contexts/RoleContext';
import i18n from './i18n';
import { useNavGroups } from './navGroups';
import { landingPath, usePages } from './pageRegistry';

const role = vi.hoisted(() => ({ current: 'test_master' as StemRole }));

vi.mock('./contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./contexts/RoleContext')>()),
  useRole: () => ({ role: role.current }),
}));

function railFor(next: StemRole): { label: string; paths: string[] }[] {
  role.current = next;
  return renderHook(() => useNavGroups()).result.current.map((group) => ({
    label: group.label,
    paths: group.items.map((item) => item.path),
  }));
}

afterEach(async () => {
  role.current = 'test_master';
  await i18n.changeLanguage('en');
});

describe('the rail per role', () => {
  it('gives a Test Master the Tests group, then Devices, Campaigns and Results directly under it', () => {
    expect(railFor('test_master')).toEqual([
      {
        label: 'Tests',
        paths: [
          '/tests/benchmark',
          '/tests/servicetest',
          '/tests/trafficgen',
          '/tests/measure',
          '/tests/certify',
        ],
      },
      { label: '', paths: ['/devices', '/campaigns', '/results'] },
    ]);
  });

  it('gives a Reflector the Reflector page and Results, and no Tests group', () => {
    expect(railFor('reflector')).toEqual([
      { label: '', paths: ['/reflector'] },
      { label: '', paths: ['/results'] },
    ]);
  });

  it('labels the Tests group in Spanish', async () => {
    await i18n.changeLanguage('es');
    expect(railFor('test_master')[0]?.label).toBe('Pruebas');
  });

  it('rebuilds the rail when the role switches and when the language changes', async () => {
    const paths = (groups: ReturnType<typeof useNavGroups>): string[] =>
      groups.flatMap((group) => group.items.map((item) => item.path));
    const { result, rerender, unmount } = renderHook(() => useNavGroups());
    expect(paths(result.current)).toContain('/tests/benchmark');

    role.current = 'reflector';
    rerender();
    expect(paths(result.current)).toEqual(['/reflector', '/results']);

    role.current = 'test_master';
    rerender();
    await act(() => i18n.changeLanguage('es'));
    expect(result.current[0]?.label).toBe('Pruebas');
    unmount();
  });

  it.each(['reflector', 'test_master'] as const)(
    'lands a %s on the first page its rail offers',
    (next) => {
      expect(landingPath(next)).toBe(railFor(next)[0]?.paths[0]);
    },
  );
});

describe('rail <-> page registry parity', () => {
  const { result, unmount } = renderHook(() => usePages());
  const pages = result.current;
  // Unmounted straight away: a hook left mounted re-renders on every later
  // locale reset, outside act().
  unmount();
  const routePaths = new Set(pages.map((page) => page.path));

  it('offers every routable page in one role or the other', () => {
    const offered = new Set([
      ...railFor('reflector').flatMap((group) => group.paths),
      ...railFor('test_master').flatMap((group) => group.paths),
    ]);
    const missing = [...routePaths].filter((path) => !offered.has(path));
    expect(missing, `pages in neither rail: ${missing.join(', ')}`).toEqual([]);
  });

  it.each(['reflector', 'test_master'] as const)(
    'points every %s rail entry at a route that exists',
    (next) => {
      const orphaned = railFor(next)
        .flatMap((group) => group.paths)
        .filter((path) => !routePaths.has(path));
      expect(orphaned).toEqual([]);
    },
  );
});
