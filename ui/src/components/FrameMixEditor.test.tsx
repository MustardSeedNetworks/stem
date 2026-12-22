/**
 * The IMIX and EMIX editors write a mix into the run config through
 * setValue, so these drive the real forms and read what reaches setConfig:
 * a mix the editor showed but never sent would measure fixed sizes only.
 */
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_EMIX, SIMPLE_IMIX } from '../forms/frameMix';
import { defaultRFC2544Config, RFC2544ConfigForm } from './RFC2544ConfigForm';
import { defaultY1564Config, Y1564ConfigForm } from './Y1564ConfigForm';

afterEach(async () => {
  await i18n.changeLanguage('en');
});

function renderRFC2544(selectedTests = ['rfc2544_throughput']) {
  const setConfig = vi.fn();
  render(
    <RFC2544ConfigForm
      config={defaultRFC2544Config}
      setConfig={setConfig}
      selectedTests={selectedTests}
    />,
  );
  return setConfig;
}

describe('IMIX editor', () => {
  it('sends Simple IMIX when switched on, and nothing when switched off', async () => {
    const setConfig = renderRFC2544();

    await userEvent.click(screen.getByTestId('imix-toggle'));
    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(expect.objectContaining({ imix: SIMPLE_IMIX })),
    );
    expect(screen.getByTestId('imix-mean')).toHaveTextContent('353.83');
    expect(screen.getByTestId('imix-summary')).toHaveTextContent('64:7, 570:4, 1518:1');

    await userEvent.click(screen.getByTestId('imix-toggle'));
    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(expect.objectContaining({ imix: undefined })),
    );
    expect(screen.queryByTestId('imix-size-0')).not.toBeInTheDocument();
  });

  it('edits, adds and removes entries', async () => {
    const setConfig = renderRFC2544(['rfc2544_latency']);
    await userEvent.click(screen.getByTestId('imix-toggle'));

    const weight = screen.getByTestId('imix-weight-2');
    await userEvent.clear(weight);
    await userEvent.type(weight, '3');
    await userEvent.click(screen.getByTestId('imix-add'));
    await userEvent.click(screen.getByTestId('imix-remove-0'));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({
          imix: [
            { size: 570, weight: 4 },
            { size: 1518, weight: 3 },
            { size: 1582, weight: 1 },
          ],
        }),
      ),
    );
  });

  it('shows why a mix is refused and keeps it out of the run config', async () => {
    const setConfig = renderRFC2544();
    await userEvent.click(screen.getByTestId('imix-toggle'));
    await waitFor(() => expect(setConfig).toHaveBeenCalled());
    setConfig.mockClear();

    const size = screen.getByTestId('imix-size-1');
    await userEvent.clear(size);
    await userEvent.type(size, '64');

    expect(await screen.findByText('Each frame size can appear once.')).toBeInTheDocument();
    expect(setConfig).not.toHaveBeenCalledWith(
      expect.objectContaining({ imix: [SIMPLE_IMIX[0], { size: 64, weight: 4 }, SIMPLE_IMIX[2]] }),
    );
  });

  it('is offered only where a test can measure it', () => {
    renderRFC2544(['rfc2544_back_to_back']);
    expect(screen.queryByTestId('imix-toggle')).not.toBeInTheDocument();
  });

  it('reads its labels from the active language', async () => {
    await i18n.changeLanguage('es');
    renderRFC2544();
    expect(screen.getByText('Medir también un flujo IMIX')).toBeInTheDocument();
  });

  it('puts an edited mix back to Simple IMIX', async () => {
    const setConfig = renderRFC2544();
    await userEvent.click(screen.getByTestId('imix-toggle'));
    await userEvent.click(screen.getByTestId('imix-remove-0'));
    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({ imix: SIMPLE_IMIX.slice(1) }),
      ),
    );

    await userEvent.click(screen.getByTestId('imix-simple'));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(expect.objectContaining({ imix: SIMPLE_IMIX })),
    );
  });
});

describe('EMIX editor', () => {
  function renderY1564() {
    const setConfig = vi.fn();
    render(
      <Y1564ConfigForm
        config={defaultY1564Config}
        setConfig={setConfig}
        selectedTests={['y1564']}
      />,
    );
    return setConfig;
  }

  it('starts from a mix the Y.1564 payload fits and sends it', async () => {
    const setConfig = renderY1564();
    await userEvent.click(screen.getByTestId('emix-toggle'));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(expect.objectContaining({ emix: DEFAULT_EMIX })),
    );
    expect(screen.queryByTestId('imix-simple')).not.toBeInTheDocument();
  });

  it('is not offered for a MEF-only selection, which runs without it', () => {
    render(
      <Y1564ConfigForm config={defaultY1564Config} setConfig={vi.fn()} selectedTests={['mef']} />,
    );
    expect(screen.queryByTestId('emix-toggle')).not.toBeInTheDocument();
  });

  it('refuses a 64-byte frame with the reason', async () => {
    renderY1564();
    await userEvent.click(screen.getByTestId('emix-toggle'));

    const size = screen.getByTestId('emix-size-0');
    await userEvent.clear(size);
    await userEvent.type(size, '64');

    expect(await screen.findByRole('alert')).toHaveTextContent(/at least 70 bytes/);
  });
});
