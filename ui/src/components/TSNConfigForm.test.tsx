/**
 * Last of the seven, and the one that already had its summary extracted —
 * TestSummarySection is now the shared TestSummary, so the last inline copy
 * of that block is gone.
 *
 * TSN's terms are standard numbers (802.1Qbv, 802.1Qbu, IEEE 1588) and the
 * metrics the DNT list already protects, so Spanish translates around them.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultTSNConfig, type TSNConfig, TSNConfigForm } from './TSNConfigForm';

function renderForm() {
  return render(
    <TSNConfigForm
      config={defaultTSNConfig}
      setConfig={() => {}}
      selectedTests={['tsn_latency', 'tsn_scheduling']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('TSNConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('PTP Synchronization')).toBeInTheDocument();
    expect(screen.getByText('Traffic Scheduling (802.1Qbv)')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Sincronización PTP')).toBeInTheDocument();
    expect(screen.queryByText('PTP Synchronization')).not.toBeInTheDocument();
  });

  it('keeps the standard numbers verbatim', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Planificación del tráfico (802.1Qbv)')).toBeInTheDocument();
    expect(screen.getByRole('button', { description: /IEEE 1588/ })).toBeInTheDocument();
  });

  it('uses the shared summary, so no form is left with its own copy', () => {
    renderForm();
    expect(screen.getByText('Test Summary')).toBeInTheDocument();
  });
});

function StatefulTSNForm() {
  const [config, setConfig] = useState<TSNConfig>(defaultTSNConfig);
  return <TSNConfigForm config={config} setConfig={setConfig} selectedTests={['tsn_latency']} />;
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   duration it first drew while the config changed underneath it (D-STEM-117). */
describe('TSNConfigForm — summary follows the form', () => {
  it('redraws the duration a changed field sets', async () => {
    render(<StatefulTSNForm />);

    const duration = screen.getByLabelText(i18n.t('settings:testConfig.tsn.params.duration'));
    await userEvent.clear(duration);
    await userEvent.type(duration, '45');

    await waitFor(() =>
      expect(
        screen.getByText(
          i18n.t('settings:testConfig.tsn.summary.duration', {
            duration: 45,
            warmup: defaultTSNConfig.warmup,
          }),
        ),
      ).toBeInTheDocument(),
    );
  });
});

describe('TSNConfigForm — a limit that contradicts another', () => {
  it('says why at the field, and keeps it out of the run config', async () => {
    const setConfig = vi.fn();
    render(
      <TSNConfigForm
        config={defaultTSNConfig}
        setConfig={setConfig}
        selectedTests={['tsn_latency']}
      />,
    );
    const field = screen.getByLabelText(/^Max Jitter/);

    fireEvent.change(field, { target: { value: '2000000' } });

    expect(await screen.findByText('Max jitter must be ≤ max latency')).toBeVisible();
    expect(field).toBeInvalid();
    expect(setConfig).not.toHaveBeenCalledWith(expect.objectContaining({ maxJitterNs: 2000000 }));
  });
});
