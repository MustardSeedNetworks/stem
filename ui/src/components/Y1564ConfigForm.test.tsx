/**
 * Second of the seven forms. The suite initialises the real i18next against
 * the real locale files, so switching the language and asserting Spanish
 * proves this form reads from them — a label that regressed to a hardcoded
 * string would still render English and fail.
 *
 * Y.1564's vocabulary is where the do-not-translate rule earns its keep: CIR,
 * FLR and the standard's own name are terms an operator matches against
 * a service order, not words to render into Spanish.
 */
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultY1564Config, Y1564ConfigForm } from './Y1564ConfigForm';

function renderForm() {
  return render(
    <Y1564ConfigForm config={defaultY1564Config} setConfig={() => {}} selectedTests={['y1564']} />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('Y1564ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Bandwidth Parameters')).toBeInTheDocument();
    expect(screen.getByText('SLA Thresholds')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Parámetros de ancho de banda')).toBeInTheDocument();
    expect(screen.getByText('Umbrales de SLA')).toBeInTheDocument();
    expect(screen.queryByText('Bandwidth Parameters')).not.toBeInTheDocument();
  });

  it('keeps the service-order vocabulary verbatim in Spanish', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('CIR (Mbps)')).toBeInTheDocument();
    expect(screen.queryByText(/CBS|EBS/)).not.toBeInTheDocument();
  });
});

/* The full test runs both parts, so it needs both durations. Selected by itself,
   it showed neither and ran with values the page did not show. */
describe('Y1564ConfigForm — durations', () => {
  it.each([
    ['y1564_config', true, false],
    ['y1564_perf', false, true],
    ['y1564', true, true],
    ['mef', true, true],
  ])('%s shows the durations it uses', (test, config, perf) => {
    render(
      <Y1564ConfigForm config={defaultY1564Config} setConfig={() => {}} selectedTests={[test]} />,
    );
    expect(screen.queryAllByLabelText('Config Step Duration (s)')).toHaveLength(config ? 1 : 0);
    expect(screen.queryAllByLabelText(/Performance Duration/)).toHaveLength(perf ? 1 : 0);
  });

  it.each([
    ['y1564_config', 0, false, 60],
    ['y1564_config', 50, false, 75],
    ['y1564_config', 50, true, 90],
    ['mef_config', 50, true, 60],
  ])('%s with EIR %i and policing %s counts every step', (test, eir, policing, seconds) => {
    render(
      <Y1564ConfigForm
        config={{ ...defaultY1564Config, frameSizes: [512], eir, policing }}
        setConfig={() => {}}
        selectedTests={[test]}
      />,
    );
    expect(screen.getByText(`Total config test: ~${seconds}s`)).toBeInTheDocument();
  });
});

/* Same defect as RFC 2544 (#1465): the checkboxes write through setValue. */
describe('Y1564ConfigForm — store sync', () => {
  it('sends a frame-size toggle to the run config on its own', async () => {
    const setConfig = vi.fn();
    render(
      <Y1564ConfigForm
        config={defaultY1564Config}
        setConfig={setConfig}
        selectedTests={['y1564']}
      />,
    );

    await userEvent.click(screen.getByRole('checkbox', { name: /9000/ }));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({ frameSizes: [128, 256, 512, 1024, 1280, 1518, 9000] }),
      ),
    );
  });

  it('takes a cleared frame size out of the run config', async () => {
    const setConfig = vi.fn();
    render(
      <Y1564ConfigForm
        config={defaultY1564Config}
        setConfig={setConfig}
        selectedTests={['y1564']}
      />,
    );

    await userEvent.click(screen.getByRole('checkbox', { name: /1280/ }));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({ frameSizes: [128, 256, 512, 1024, 1518] }),
      ),
    );
  });

  it('refuses a delay variation limit above the delay limit, and keeps it from the run', async () => {
    const setConfig = vi.fn();
    render(
      <Y1564ConfigForm
        config={defaultY1564Config}
        setConfig={setConfig}
        selectedTests={['y1564']}
      />,
    );

    const fdv = screen.getByLabelText(/Max FDV/);
    await userEvent.clear(fdv);
    await userEvent.type(fdv, '20');

    expect(
      await screen.findByText('Frame Delay Variation threshold must be ≤ Frame Delay threshold'),
    ).toBeInTheDocument();
    expect(setConfig).not.toHaveBeenCalledWith(expect.objectContaining({ fdvThreshold: 20 }));
  });
});
