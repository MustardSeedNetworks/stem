import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { defaultProbeConfig, type ProbeConfig, ProbeConfigForm } from './ProbeConfigForm';

function renderForm() {
  return render(
    <ProbeConfigForm
      config={defaultProbeConfig}
      setConfig={() => {}}
      selectedTests={['udp_probe']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('ProbeConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Probe Parameters')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Parámetros de la sonda')).toBeInTheDocument();
    expect(screen.queryByText('Probe Parameters')).not.toBeInTheDocument();
  });

  // The probe is UDP: it has no MEP, MEG or CCM to set (stem#2545).
  it('offers no Ethernet OAM setting', () => {
    const { container } = renderForm();
    expect(container).not.toHaveTextContent(/MEP|MEG|CCM|1731/);
  });

  it('offers only the probe frame sizes, not the sweep list', () => {
    renderForm();

    expect(screen.getByRole('option', { name: '128 B (min)' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: '1518 B (max)' })).toBeInTheDocument();
    /* Jumbo frames are not a probe size, and adopting the shared
       sweep list wholesale would have quietly offered them. */
    expect(screen.queryByRole('option', { name: /9000/ })).not.toBeInTheDocument();
    /* The extended payload does not fit a 64-byte frame (stem#1555). */
    expect(screen.queryByRole('option', { name: /^64 B/ })).not.toBeInTheDocument();
  });
});

function StatefulProbeForm() {
  const [config, setConfig] = useState<ProbeConfig>(defaultProbeConfig);
  return <ProbeConfigForm config={config} setConfig={setConfig} selectedTests={['udp_probe']} />;
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   count it first drew while the config changed underneath it (D-STEM-117). */
describe('ProbeConfigForm — summary follows the form', () => {
  it('redraws the count a changed field sets', async () => {
    render(<StatefulProbeForm />);

    const count = screen.getByLabelText(i18n.t('settings:testConfig.probe.measurement.count'));
    await userEvent.clear(count);
    await userEvent.type(count, '45');

    await waitFor(() =>
      expect(
        screen.getByText(
          i18n.t('settings:testConfig.probe.summary.frame', {
            size: 128,
            interval: 100,
            count: 45,
          }),
        ),
      ).toBeInTheDocument(),
    );
  });
});
