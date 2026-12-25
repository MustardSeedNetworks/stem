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
    ['en', 'up to 1.501 ms to a mean delay and up to 2.100 ms to a maximum.'],
    ['es', 'hasta 1,501 ms a un retardo medio y hasta 2,100 ms a un máximo.'],
  ])('says in %s what this computer can have added to a delay', async (lang, share) => {
    await i18n.changeLanguage(lang);
    const step = { testType: 'rfc2544_latency', module: 'benchmark', status: 'completed' };
    const data = [
      { loadPct: 50, hostMeanNs: 1_501_000, hostMaxNs: 1_600_000 },
      { loadPct: 100, hostMeanNs: 9_000, hostMaxNs: 2_100_000 },
    ];
    render(
      <TestResults
        testStatus="completed"
        result={{ ...step, data, steps: [{ ...step, result: { ...step, data } }] }}
      />,
    );

    const notes = screen.getAllByTestId('host-delay-note');
    expect(notes).toHaveLength(2);
    for (const note of notes) expect(note).toHaveTextContent(share);
    expect(screen.getByTestId('run-plan-result-0')).toContainElement(notes[1] ?? null);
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
