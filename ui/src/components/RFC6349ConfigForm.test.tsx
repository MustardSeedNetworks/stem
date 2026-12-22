/**
 * Sixth of the seven. RFC 6349 is TCP throughput, so its vocabulary is
 * transport terms an operator reads in a capture — RTT, MSS, RWND, BDP — and
 * translating them would make the form harder to use, not easier.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultRFC6349Config, type RFC6349Config, RFC6349ConfigForm } from './RFC6349ConfigForm';

function renderForm() {
  return render(
    <RFC6349ConfigForm
      config={defaultRFC6349Config}
      setConfig={() => {}}
      selectedTests={['rfc6349_throughput']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('RFC6349ConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Network Parameters')).toBeInTheDocument();
    expect(screen.getByText('TCP Parameters')).toBeInTheDocument();
  });

  it('follows the active language instead of staying English', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('Parámetros de red')).toBeInTheDocument();
    expect(screen.queryByText('Network Parameters')).not.toBeInTheDocument();
  });

  it('keeps the transport vocabulary verbatim', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    expect(screen.getByText('MSS')).toBeInTheDocument();
    /* RWND and RTT appear in more than one place — a label and the summary —
       which is itself the point: the same term everywhere it is read. */
    expect(screen.getAllByText(/RWND/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/RTT/).length).toBeGreaterThan(0);
  });

  it('translates a mode name without renumbering its wire value', async () => {
    await i18n.changeLanguage('es');
    renderForm();

    const downstream = screen.getByRole<HTMLOptionElement>('option', { name: 'Bajada' });
    expect(downstream.value).toBe('2');
  });
});

function StatefulRFC6349Form() {
  const [config, setConfig] = useState<RFC6349Config>(defaultRFC6349Config);
  return (
    <RFC6349ConfigForm
      config={config}
      setConfig={setConfig}
      selectedTests={['rfc6349_throughput']}
    />
  );
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   duration it first drew while the config changed underneath it (D-STEM-117). */
describe('RFC6349ConfigForm — summary follows the form', () => {
  it('redraws the duration a changed field sets', async () => {
    render(<StatefulRFC6349Form />);

    const duration = screen.getByLabelText(i18n.t('settings:testConfig.rfc6349.tcp.duration'));
    await userEvent.clear(duration);
    await userEvent.type(duration, '45');

    await waitFor(() =>
      expect(
        screen.getByText(i18n.t('settings:testConfig.rfc6349.summary.duration', { duration: 45 })),
      ).toBeInTheDocument(),
    );
  });
});

describe('RFC6349ConfigForm — a limit that contradicts another', () => {
  it('says why at the field, and keeps it out of the run config', async () => {
    const setConfig = vi.fn();
    render(
      <RFC6349ConfigForm
        config={defaultRFC6349Config}
        setConfig={setConfig}
        selectedTests={['rfc6349_throughput']}
      />,
    );
    const field = screen.getByLabelText(/^Min RTT/);

    fireEvent.change(field, { target: { value: '500' } });

    expect(await screen.findByText('Minimum RTT must be ≤ maximum RTT')).toBeVisible();
    expect(field).toBeInvalid();
    expect(setConfig).not.toHaveBeenCalledWith(expect.objectContaining({ minRTTMs: 500 }));
  });
});
