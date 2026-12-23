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
          data: { hostStallMaxMs: 31, hostLimited: true },
        }}
      />,
    );

    expect(screen.getByTestId('host-limited-warning')).toHaveTextContent(
      'El equipo de prueba se detuvo hasta 31.0 ms',
    );
  });

  it.each([
    ['en', '100 Mbps, entered by the operator; the port reports 1000 Mbps', "The far end's link"],
    [
      'es',
      '100 Mbps, introducida por el operador; el puerto indica 1000 Mbps',
      'No se comprobó la velocidad',
    ],
  ])(
    'says in %s which speed the run went by, and what nobody checked',
    async (lang, speed, far) => {
      await i18n.changeLanguage(lang);
      const step = { testType: 'udp_probe', module: 'measure', status: 'completed' };
      render(
        <TestResults
          testStatus="completed"
          result={{
            ...step,
            linkSpeed: { mbps: 100, source: 'entered', portMbps: 1000 },
            steps: [{ ...step, result: { ...step, farEndUnchecked: true } }],
          }}
        />,
      );

      expect(screen.getByTestId('result-link-speed')).toHaveTextContent(speed);
      expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent(far);
    },
  );
});
