/**
 * The path checks' vocabulary is transport terms an operator reads in a
 * capture — RTT, MSS, RWND, BDP — and translating them would make the form
 * harder to use, not easier.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import i18n from 'i18next';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  defaultPathCheckConfig,
  type PathCheckConfig,
  PathCheckConfigForm,
} from './PathCheckConfigForm';

function renderForm() {
  return render(
    <PathCheckConfigForm
      config={defaultPathCheckConfig}
      setConfig={() => {}}
      selectedTests={['pathcheck_throughput']}
    />,
  );
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('PathCheckConfigForm — i18n', () => {
  it('renders its labels from the locale files', () => {
    renderForm();
    expect(screen.getByText('Network Parameters')).toBeInTheDocument();
    expect(screen.getByText('Segment and Window')).toBeInTheDocument();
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

  // A looped path cannot carry one direction alone, and nothing here is TCP
  // (stem#2520).
  it('offers no direction, and does not call itself RFC 6349', () => {
    const { container } = renderForm();
    expect(container.querySelector('[name="mode"]')).toBeNull();
    expect(container).not.toHaveTextContent('6349');
  });
});

function StatefulPathCheckForm() {
  const [config, setConfig] = useState<PathCheckConfig>(defaultPathCheckConfig);
  return (
    <PathCheckConfigForm
      config={config}
      setConfig={setConfig}
      selectedTests={['pathcheck_throughput']}
    />
  );
}

/* The React Compiler memoizes a render-time watch(), so the summary kept the
   duration it first drew while the config changed underneath it (D-STEM-117). */
describe('PathCheckConfigForm — summary follows the form', () => {
  it('redraws the duration a changed field sets', async () => {
    render(<StatefulPathCheckForm />);

    const duration = screen.getByLabelText(i18n.t('settings:testConfig.pathCheck.tcp.duration'));
    await userEvent.clear(duration);
    await userEvent.type(duration, '45');

    await waitFor(() =>
      expect(
        screen.getByText(
          i18n.t('settings:testConfig.pathCheck.summary.duration', { duration: 45 }),
        ),
      ).toBeInTheDocument(),
    );
  });
});

describe('PathCheckConfigForm — a limit that contradicts another', () => {
  it('says why at the field, and keeps it out of the run config', async () => {
    const setConfig = vi.fn();
    render(
      <PathCheckConfigForm
        config={defaultPathCheckConfig}
        setConfig={setConfig}
        selectedTests={['pathcheck_throughput']}
      />,
    );
    const field = screen.getByLabelText(/^Min RTT/);

    fireEvent.change(field, { target: { value: '500' } });

    expect(await screen.findByText('Minimum RTT must be ≤ maximum RTT')).toBeVisible();
    expect(field).toBeInvalid();
    expect(setConfig).not.toHaveBeenCalledWith(expect.objectContaining({ minRTTMs: 500 }));
  });
});
