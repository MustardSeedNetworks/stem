/**
 * Fourth of the seven. Y.1731's field names are the protocol's own
 * identifiers — MEP, MEG, CCM — and an operator matches them against a
 * network design document, so Spanish translates the prose around them and
 * leaves them alone.
 */
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { defaultY1731Config, type Y1731Config, Y1731ConfigForm } from './Y1731ConfigForm';

function renderForm() {
  return render(
    <Y1731ConfigForm
      config={defaultY1731Config}
      setConfig={() => {}}
      selectedTests={['y1731_delay', 'y1731_loss']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('Y1731ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('MEP/MEG Configuration')).toBeInTheDocument();
    expect(screen.getByText('Measurement Parameters')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Parámetros de medición')).toBeInTheDocument();
    expect(screen.queryByText('Measurement Parameters')).not.toBeInTheDocument();
  });

  it('leaves the protocol identifiers alone', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('MEP ID')).toBeInTheDocument();
    expect(screen.getByText('MEG ID')).toBeInTheDocument();
  });

  it('offers only the OAM frame sizes, not the sweep list', () => {
    renderForm();

    expect(screen.getByRole('option', { name: '128 B (min)' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: '1518 B (max)' })).toBeInTheDocument();
    /* Jumbo frames are not an OAM measurement size, and adopting the shared
       sweep list wholesale would have quietly offered them. */
    expect(screen.queryByRole('option', { name: /9000/ })).not.toBeInTheDocument();
    /* The extended payload does not fit a 64-byte frame (stem#1555). */
    expect(screen.queryByRole('option', { name: /^64 B/ })).not.toBeInTheDocument();
  });
});

function StatefulY1731Form() {
  const [config, setConfig] = useState<Y1731Config>(defaultY1731Config);
  return <Y1731ConfigForm config={config} setConfig={setConfig} selectedTests={['y1731_delay']} />;
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   duration it first drew while the config changed underneath it (D-STEM-117). */
describe('Y1731ConfigForm — summary follows the form', () => {
  it('redraws the duration a changed field sets', async () => {
    render(<StatefulY1731Form />);

    const duration = screen.getByLabelText(
      i18n.t('settings:testConfig.y1731.measurement.duration'),
    );
    await userEvent.clear(duration);
    await userEvent.type(duration, '45');

    await waitFor(() =>
      expect(
        screen.getByText(i18n.t('settings:testConfig.y1731.summary.duration', { duration: 45 })),
      ).toBeInTheDocument(),
    );
  });
});
