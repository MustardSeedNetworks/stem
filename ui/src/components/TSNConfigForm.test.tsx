/**
 * Last of the seven, and the one that already had its summary extracted —
 * TestSummarySection is now the shared TestSummary, so the last inline copy
 * of that block is gone.
 *
 * TSN's metrics are on the DNT list, so Spanish translates around them.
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
      selectedTests={['tsn_latency']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('TSNConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Limits')).toBeInTheDocument();
    expect(screen.getByLabelText('Max Latency (ns)')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Límites')).toBeInTheDocument();
    expect(screen.queryByText('Limits')).not.toBeInTheDocument();
  });

  it('allows no loss unless the operator does', () => {
    renderForm();
    expect(screen.getByLabelText('Max Loss (%)')).toHaveValue(0);
    expect(screen.getByText(/≤0% loss/)).toBeInTheDocument();
  });

  // Nothing measures these, so the form must not offer them (stem#2522).
  it('offers no gate, PTP, preemption or traffic class setting', () => {
    renderForm();
    const fields = [...screen.getByTestId('tsn-config-form').querySelectorAll('input[name]')];
    expect(fields.map((field) => field.getAttribute('name'))).toEqual([
      'duration',
      'warmup',
      'maxLatencyNs',
      'maxMeanDeviationNs',
      'maxLossPct',
    ]);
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
    const field = screen.getByLabelText(/^Max Mean Deviation/);

    fireEvent.change(field, { target: { value: '2000000' } });

    expect(await screen.findByText('Max mean deviation must be ≤ max latency')).toBeVisible();
    expect(field).toBeInvalid();
    expect(setConfig).not.toHaveBeenCalledWith(
      expect.objectContaining({ maxMeanDeviationNs: 2000000 }),
    );
  });
});
