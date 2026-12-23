/**
 * Each route's lazy component resolves to its own page: the registry's path
 * -> module wiring, exercised through the real lazy loaders with the page
 * bodies stubbed.
 */
import { render, renderHook, screen } from '@testing-library/react';
import { Suspense } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { usePages } from './pageRegistry';

vi.mock('./pages/ReflectorPage', () => ({
  ReflectorPage: () => <div data-testid="stub-reflector" />,
}));
vi.mock('./pages/BenchmarkPage', () => ({
  BenchmarkPage: () => <div data-testid="stub-benchmark" />,
}));
vi.mock('./pages/ServiceTestPage', () => ({
  ServiceTestPage: () => <div data-testid="stub-servicetest" />,
}));
vi.mock('./pages/TrafficGenPage', () => ({
  TrafficGenPage: () => <div data-testid="stub-trafficgen" />,
}));
vi.mock('./pages/MeasurePage', () => ({
  MeasurePage: () => <div data-testid="stub-measure" />,
}));
vi.mock('./pages/CertifyPage', () => ({
  CertifyPage: () => <div data-testid="stub-certify" />,
}));
vi.mock('./pages/CampaignsPage', () => ({
  CampaignsPage: () => <div data-testid="stub-campaigns" />,
}));
vi.mock('./pages/DevicesPage', () => ({
  DevicesPage: () => <div data-testid="stub-devices" />,
}));
vi.mock('./pages/HistoryPage', () => ({
  HistoryPage: () => <div data-testid="stub-history" />,
}));

describe('usePages components', () => {
  it.each([
    ['/reflector', 'stub-reflector'],
    ['/tests/benchmark', 'stub-benchmark'],
    ['/tests/servicetest', 'stub-servicetest'],
    ['/tests/trafficgen', 'stub-trafficgen'],
    ['/tests/measure', 'stub-measure'],
    ['/tests/certify', 'stub-certify'],
    ['/campaigns', 'stub-campaigns'],
    ['/devices', 'stub-devices'],
    ['/results', 'stub-history'],
  ])('%s renders its own page', async (path, testId) => {
    const { result } = renderHook(() => usePages());
    const Page = result.current.find((page) => page.path === path)?.component;
    expect(Page, `${path} has a component`).toBeDefined();
    if (Page === undefined) {
      return;
    }

    render(
      <Suspense fallback={null}>
        <Page />
      </Suspense>,
    );

    expect(await screen.findByTestId(testId)).toBeInTheDocument();
  });
});
