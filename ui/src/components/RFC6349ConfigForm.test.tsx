import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { defaultRFC6349Config, RFC6349ConfigForm } from './RFC6349ConfigForm';

function renderForm(selectedTests = ['rfc6349_throughput']) {
  const setConfig = vi.fn();
  render(
    <RFC6349ConfigForm
      config={defaultRFC6349Config}
      setConfig={setConfig}
      selectedTests={selectedTests}
    />,
  );
  return setConfig;
}

describe('RFC6349ConfigForm', () => {
  it('says that a run without a limit has no pass or fail', () => {
    renderForm();
    expect(screen.getByTestId('rfc6349-config-form')).toHaveTextContent(/no pass or fail/);
  });

  it.each([
    [/^Most transfer time ratio/, '0.9', 'The ratio must be 0 or at least 1'],
    [/^TCP window/, '100', 'The window must be 0 or at least 4096 bytes'],
    [/^Streams/, '65', 'Streams must be at most 64'],
  ])('refuses %s of %s at the field, and keeps it from the run', async (label, value, message) => {
    const setConfig = renderForm();
    const field = screen.getByLabelText(label);

    fireEvent.change(field, { target: { value } });

    expect(await screen.findByText(message)).toBeVisible();
    expect(field).toBeInvalid();
    expect(setConfig).not.toHaveBeenCalled();
  });

  it('passes a limit on', async () => {
    const setConfig = renderForm();
    fireEvent.change(screen.getByLabelText(/^Least TCP efficiency/), { target: { value: '99.5' } });
    await waitFor(() =>
      expect(setConfig).toHaveBeenCalledWith(expect.objectContaining({ minEfficiencyPct: 99.5 })),
    );
  });

  it('is absent when the test is not selected', () => {
    renderForm(['pathcheck_rtt']);
    expect(screen.queryByTestId('rfc6349-config-form')).toBeNull();
  });
});
