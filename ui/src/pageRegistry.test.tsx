/**
 * Guards the registry's locale contract: every route resolves real copy
 * in both locales, and every page wears its rail group as its kicker.
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MODULE_FEATURES } from './constants/moduleFeatures';
import type { StemRole } from './contexts/RoleContext';
import i18n from './i18n';
import { useNavGroups } from './navGroups';
import { usePages } from './pageRegistry';

const role = vi.hoisted(() => ({ current: 'test_master' as StemRole }));

vi.mock('./contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./contexts/RoleContext')>()),
  useRole: () => ({ role: role.current }),
}));

/** Both roles' rails together: every page sits in one of them. */
function railLabels(): Map<string, string> {
  const labels = new Map<string, string>();
  for (const next of ['reflector', 'test_master'] as const) {
    role.current = next;
    for (const group of renderHook(() => useNavGroups()).result.current) {
      for (const item of group.items) {
        labels.set(item.path, item.label);
      }
    }
  }
  role.current = 'test_master';
  return labels;
}

/** The rail group each page sits under, by path; absent means no group. */
function railGroups(): Map<string, string> {
  const groups = new Map<string, string>();
  for (const next of ['reflector', 'test_master'] as const) {
    role.current = next;
    for (const group of renderHook(() => useNavGroups()).result.current) {
      for (const item of group.items) {
        if (group.label) {
          groups.set(item.path, group.label);
        }
      }
    }
  }
  role.current = 'test_master';
  return groups;
}

describe('page registry translations', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('en');
  });

  it.each(['en', 'es'])('resolves page metadata in %s', async (language) => {
    await i18n.changeLanguage(language);
    const { result, unmount } = renderHook(() => usePages());

    for (const page of result.current) {
      // An unresolved key falls back to the key itself, e.g. "reflector.title".
      expect(page.label, `${page.path} label`).not.toContain('.label');
      expect(page.description, `${page.path} description`).not.toContain('.description');
    }
    unmount();
  });

  it.each(['en', 'es'])(
    'gives every page its rail group as its kicker in %s, and none without one',
    async (language) => {
      await i18n.changeLanguage(language);
      const groups = railGroups();
      const { result } = renderHook(() => usePages());

      for (const page of result.current) {
        expect(page.kicker, `${page.path} kicker`).toBe(groups.get(page.path) ?? '');
      }
    },
  );

  it.each([
    ['/tests/benchmark', 'Throughput (RFC 2544)'],
    ['/tests/servicetest', 'Service activation (Y.1564)'],
    ['/tests/trafficgen', 'Traffic generator'],
    ['/tests/measure', 'UDP probe'],
    ['/tests/certify', 'Compliance (RFC 2889 / TSN)'],
  ])('titles %s "%s"', (path, title) => {
    const { result } = renderHook(() => usePages());

    expect(result.current.find((page) => page.path === path)?.label).toBe(title);
  });

  it('puts every test module under the Tests group', () => {
    const groups = railGroups();
    for (const path of Object.keys(MODULE_FEATURES)) {
      expect(groups.get(path), path).toBe('Tests');
    }
  });
});

describe('rail <-> header label agreement', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('en');
  });

  it.each(['en', 'es'])(
    'labels a route the same in the rail and the registry in %s',
    async (language) => {
      await i18n.changeLanguage(language);
      const pages = renderHook(() => usePages()).result.current;
      const railLabel = railLabels();
      for (const page of pages) {
        expect(railLabel.get(page.path), `${page.path} rail label`).toBe(page.label);
      }
    },
  );

  it.each([
    [
      'en',
      {
        '/reflector': 'Reflector',
        '/tests/benchmark': 'Throughput (RFC 2544)',
        '/tests/servicetest': 'Service activation (Y.1564)',
        '/tests/trafficgen': 'Traffic generator',
        '/tests/measure': 'UDP probe',
        '/tests/certify': 'Compliance (RFC 2889 / TSN)',
        '/devices': 'Devices',
        '/campaigns': 'Campaigns',
        '/results': 'Results',
      },
    ],
    [
      'es',
      {
        '/reflector': 'Reflector',
        '/tests/benchmark': 'Throughput (RFC 2544)',
        '/tests/servicetest': 'Activación de servicio (Y.1564)',
        '/tests/trafficgen': 'Generador de tráfico',
        '/tests/measure': 'Sonda UDP',
        '/tests/certify': 'Conformidad (RFC 2889 / TSN)',
        '/devices': 'Dispositivos',
        '/campaigns': 'Campañas',
        '/results': 'Resultados',
      },
    ],
  ])('names each page as the owner approved in %s', async (language, want) => {
    await i18n.changeLanguage(language);
    expect(Object.fromEntries(railLabels())).toEqual(want);
  });
});

describe('usePages', () => {
  it('lands on the reflector', () => {
    const { result } = renderHook(() => usePages());

    expect(result.current[0]?.path).toBe('/reflector');
  });

  it('declares every path exactly once', () => {
    const { result } = renderHook(() => usePages());
    const paths = result.current.map((p) => p.path);

    expect(new Set(paths).size).toBe(paths.length);
  });

  it('gives every page a component', () => {
    const { result } = renderHook(() => usePages());

    for (const page of result.current) {
      expect(page.component, `${page.path} component`).toBeDefined();
    }
  });
});

describe('usePages — lazy routes', () => {
  // Path -> the module and named export the registry lazy-loads. Kept
  // explicit so a renamed export fails here rather than on the operator's
  // first navigation; the coverage assertion below stops it going stale.
  const lazyRoutes: Record<string, () => Promise<Record<string, unknown>>> = {
    '/tests/benchmark': () => import('./pages/BenchmarkPage'),
    '/tests/servicetest': () => import('./pages/ServiceTestPage'),
    '/tests/trafficgen': () => import('./pages/TrafficGenPage'),
    '/tests/measure': () => import('./pages/MeasurePage'),
    '/tests/certify': () => import('./pages/CertifyPage'),
    '/campaigns': () => import('./pages/CampaignsPage'),
    '/devices': () => import('./pages/DevicesPage'),
    '/results': () => import('./pages/HistoryPage'),
  };
  const exportNames: Record<string, string> = {
    '/tests/benchmark': 'BenchmarkPage',
    '/tests/servicetest': 'ServiceTestPage',
    '/tests/trafficgen': 'TrafficGenPage',
    '/tests/measure': 'MeasurePage',
    '/tests/certify': 'CertifyPage',
    '/campaigns': 'CampaignsPage',
    '/devices': 'DevicesPage',
    '/results': 'HistoryPage',
  };

  it('covers every non-eager route', () => {
    const { result } = renderHook(() => usePages());
    const deferred = result.current.map((p) => p.path).filter((path) => path !== '/reflector');

    expect(deferred.sort()).toEqual(Object.keys(lazyRoutes).sort());
  });

  it.each(Object.keys(lazyRoutes))('%s still exports the component it lazy-loads', async (path) => {
    const mod = await lazyRoutes[path]();

    expect(mod[exportNames[path]], `${path}: ${exportNames[path]}`).toBeTypeOf('function');
  });
});

/**
 * CI's phone-width job visits a hand-listed set of routes: the reusable
 * workflow cannot read this registry. A page added here but not there would
 * ship without ever being checked at 390px, with the job still green.
 */
describe('pageRegistry <-> phone-width routes', () => {
  it('checks every registered page at phone width', () => {
    const ci = readFileSync(resolve(import.meta.dirname, '../../.github/workflows/ci.yml'), 'utf8');
    const job = ci.slice(ci.indexOf('\n  phone-width:\n'));
    const routes = /^ {6}routes: '(.+)'$/m.exec(job)?.[1];
    expect(routes, 'phone-width job has no routes input').toBeDefined();

    const byPath = (a: string, b: string) => a.localeCompare(b);
    const { result: pages } = renderHook(() => usePages());
    expect((JSON.parse(routes ?? '[]') as string[]).sort(byPath)).toEqual(
      pages.current.map((page) => page.path).sort(byPath),
    );
  });
});
