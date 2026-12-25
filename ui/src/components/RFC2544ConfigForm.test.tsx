/**
 * The seven test-config forms are the product's primary configuration
 * surface and had no i18n at all: a Spanish operator got a translated shell
 * around an entirely English form, and CI reported nothing, because the i18n
 * job validates the locale files that exist rather than the surfaces that
 * never call t().
 *
 * These pin the wiring for the first form migrated. The test setup
 * initialises the real i18next against the real locale files, so asserting
 * on Spanish text asserts that this form reads from them — a form that
 * regressed to a hardcoded string would still render English here.
 */
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultRFC2544Config, type RFC2544Config, RFC2544ConfigForm } from './RFC2544ConfigForm';

const ALL_TESTS = ['rfc2544_throughput', 'rfc2544_frame_loss'];

function renderForm() {
  return render(
    <RFC2544ConfigForm
      config={defaultRFC2544Config}
      setConfig={() => {}}
      selectedTests={ALL_TESTS}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('RFC2544ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Duration per Test (s)')).toBeInTheDocument();
    expect(screen.getByText('Frame Sizes')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Duración por prueba (s)')).toBeInTheDocument();
    expect(screen.getByText('Tamaños de trama')).toBeInTheDocument();
    expect(screen.queryByText('Duration per Test (s)')).not.toBeInTheDocument();
  });

  it('keeps standard and metric terms verbatim in Spanish', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    /* The locale gate's do-not-translate list covers these; asserting it at
       the surface as well means a form that hand-builds a translated string
       from parts cannot slip past the JSON-level check. The standard's name
       reaches the user through the frame-size group's hint. */
    expect(screen.getAllByText(/RFC 2544/).length).toBeGreaterThan(0);
    expect(screen.getByText('Búsqueda de throughput')).toBeInTheDocument();
  });

  it('says which tests are selected in the summary, in the active language', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText(/Pruebas seleccionadas/)).toBeInTheDocument();
    expect(screen.getByText(/Tiempo estimado/)).toBeInTheDocument();
  });
});

// Latency, recovery and reset find the throughput first, with the search's settings.
describe('RFC2544ConfigForm — throughput search', () => {
  it.each([
    ['rfc2544_throughput', true],
    ['rfc2544_system_recovery', true],
    ['rfc2544_reset', true],
    ['rfc2544_latency', true],
    ['rfc2544_frame_loss', false],
    ['rfc2544_back_to_back', false],
  ])('%s shows the search settings: %s', (test, shown) => {
    render(
      <RFC2544ConfigForm
        config={defaultRFC2544Config}
        setConfig={() => {}}
        selectedTests={[test]}
      />,
    );
    expect(screen.queryAllByLabelText(/Resolution/)).toHaveLength(Number(shown));
    expect(screen.queryAllByLabelText(/Max Acceptable Loss/)).toHaveLength(Number(shown));
    expect(screen.queryAllByText(/% resolution/)).toHaveLength(Number(shown));
  });
});

/* The preview listed loads from 0%, which the sweep never offers (#1759). */
describe('RFC2544ConfigForm — frame loss step', () => {
  it.each([
    [10, 10],
    [40, 3],
    [0.1, 901],
  ])('previews the load levels a %s%% step runs', (stepSize, levels) => {
    render(
      <RFC2544ConfigForm
        config={{ ...defaultRFC2544Config, stepSize }}
        setConfig={() => {}}
        selectedTests={['rfc2544_frame_loss']}
      />,
    );
    expect(
      screen.getByText(`${levels} load levels between 100% and 10% of line rate`),
    ).toBeInTheDocument();
  });
});

/* The frame-size checkboxes write through setValue, not a registered input,
   so a store sync that listens only for typed input never sees them: the
   form showed the new sizes and the run started with the old ones (#1465). */
describe('RFC2544ConfigForm — store sync', () => {
  it('sends a frame-size toggle to the run config on its own', async () => {
    const setConfig = vi.fn();
    render(
      <RFC2544ConfigForm
        config={defaultRFC2544Config}
        setConfig={setConfig}
        selectedTests={ALL_TESTS}
      />,
    );

    await userEvent.click(screen.getByRole('checkbox', { name: /1518/ }));

    await waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({ frameSizes: [64, 128, 256, 512, 1024, 1280] }),
      ),
    );
  });
});

function StatefulForm({ onConfig }: { onConfig: (c: RFC2544Config) => void }) {
  const [config, setConfig] = useState(defaultRFC2544Config);
  return (
    <RFC2544ConfigForm
      config={config}
      setConfig={(next) => {
        setConfig(next);
        onConfig(next);
      }}
      selectedTests={['rfc2544_throughput']}
    />
  );
}

/* The React Compiler memoizes a render-time watch(), so a frame-size box kept
   its first tick while the config dropped the size underneath it. */
describe('RFC2544ConfigForm — frame sizes and IMIX', () => {
  it('redraws a frame-size box when it is unticked', async () => {
    render(<StatefulForm onConfig={() => {}} />);

    await userEvent.click(screen.getByTestId('rfc2544-frame-size-64'));

    await waitFor(() => expect(screen.getByTestId('rfc2544-frame-size-64')).not.toBeChecked());
  });

  it('runs the IMIX alone once every fixed size is unticked', async () => {
    const onConfig = vi.fn();
    render(<StatefulForm onConfig={onConfig} />);

    await userEvent.click(screen.getByTestId('imix-toggle'));
    for (const size of defaultRFC2544Config.frameSizes) {
      await userEvent.click(screen.getByTestId(`rfc2544-frame-size-${size}`));
    }

    await waitFor(() =>
      expect(onConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({ frameSizes: [], imix: expect.any(Array) }),
      ),
    );
    expect(screen.queryByText(/^Frame sizes:/)).not.toBeInTheDocument();
  });
});
