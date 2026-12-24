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
      selectedTests={['rfc2889_forwarding']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('RFC2889ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Limits')).toBeInTheDocument();
    expect(screen.getByText('Test Parameters')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Límites')).toBeInTheDocument();
    expect(screen.queryByText('Limits')).not.toBeInTheDocument();
  });

  it('names the tests that are selected', () => {
    render(
      <RFC2889ConfigForm
        config={defaultRFC2889Config}
        setConfig={() => {}}
        selectedTests={['rfc2889_broadcast']}
      />,
    );
    expect(screen.getByText(/^Selected tests:/i)).toHaveTextContent(/broadcast/i);
    expect(screen.getByText(/^Selected tests:/i)).not.toHaveTextContent(/two ports/i);
  });

  // One port pair has no pattern, port count or address table to set (stem#2521).
  it('offers no setting the test does not read', () => {
    const { container } = renderForm();
    for (const name of ['pattern', 'portCount', 'addressCount']) {
      expect(container.querySelector(`[name="${name}"]`)).toBeNull();
    }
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
