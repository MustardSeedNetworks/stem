/**
 * Fifth of the seven. RFC 2889's traffic patterns are wire values with names
 * beside them, so the test pins that translating the name cannot renumber the
 * value the daemon receives.
 */
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { defaultRFC2889Config, type RFC2889Config, RFC2889ConfigForm } from './RFC2889ConfigForm';

function renderForm() {
  return render(
    <RFC2889ConfigForm
      config={defaultRFC2889Config}
      setConfig={() => {}}
      selectedTests={['rfc2889_forwarding', 'rfc2889_learning']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('RFC2889ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Switch Configuration')).toBeInTheDocument();
    expect(screen.getByText('Test Parameters')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Configuración del switch')).toBeInTheDocument();
    expect(screen.queryByText('Switch Configuration')).not.toBeInTheDocument();
  });

  it('translates a pattern name without renumbering its wire value', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    const fullMesh = screen.getByRole<HTMLOptionElement>('option', { name: 'Malla completa' });
    expect(fullMesh.value).toBe('0');
    const broadcast = screen.getByRole<HTMLOptionElement>('option', { name: 'Difusión' });
    expect(broadcast.value).toBe('2');
  });

  it('keeps the standard name verbatim in the field hints', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getAllByText(/RFC 2889/).length).toBeGreaterThan(0);
  });
});

function StatefulRFC2889Form() {
  const [config, setConfig] = useState<RFC2889Config>(defaultRFC2889Config);
  return (
    <RFC2889ConfigForm
      config={config}
      setConfig={setConfig}
      selectedTests={['rfc2889_forwarding']}
    />
  );
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   duration it first drew while the config changed underneath it (D-STEM-117). */
describe('RFC2889ConfigForm — summary follows the form', () => {
  it('redraws the duration a changed field sets', async () => {
    render(<StatefulRFC2889Form />);

    const duration = screen.getByLabelText(i18n.t('settings:testConfig.rfc2889.params.duration'));
    await userEvent.clear(duration);
    await userEvent.type(duration, '45');

    await waitFor(() =>
      expect(
        screen.getByText(
          i18n.t('settings:testConfig.rfc2889.summary.duration', {
            duration: 45,
            warmup: defaultRFC2889Config.warmup,
          }),
        ),
      ).toBeInTheDocument(),
    );
  });
});
