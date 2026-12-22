/**
 * TestResults.i18n.test.tsx — the result header renders real locale copy.
 *
 * The module line was `Module: {result.module}`, JSX text that ends at an
 * expression, which the shared gate could not see until .github#100. These
 * import the real i18n instance so a missing key or an English fragment fails.
 */
import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import { TestResults } from './TestResults';

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('TestResults — real locale copy', () => {
  it('names the module in Spanish under es', async () => {
    await i18n.changeLanguage('es');
    render(
      <TestResults
        testStatus="completed"
        result={{
          testType: 'rfc2544_throughput',
          module: 'benchmark',
          status: 'completed',
          verdict: 'pass',
        }}
      />,
    );

    // The daemon's module id reads as the rail names the module.
    expect(screen.getByText('Módulo: Throughput (RFC 2544)')).toBeInTheDocument();
    expect(screen.queryByText(/Module:/)).toBeNull();
  });

  it('warns about a test-host stall in Spanish under es', async () => {
    await i18n.changeLanguage('es');
    render(
      <TestResults
        testStatus="completed"
        result={{
          testType: 'y1564_perf',
          module: 'certify',
          status: 'completed',
          verdict: 'fail',
          data: { HostStallMaxMs: 31, HostLimited: true },
        }}
      />,
    );

    expect(screen.getByTestId('host-limited-warning')).toHaveTextContent(
      'El equipo de prueba se detuvo hasta 31.0 ms',
    );
  });
});
