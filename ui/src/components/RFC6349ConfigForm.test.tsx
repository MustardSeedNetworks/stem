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
    [/^Most transfer time ratio/, '0.9', /^Enter a number from 1 to 1000\. Or enter 0/],
    [/^TCP window/, '100', /^Enter a whole number from 4096 to 1073741824.bytes\. Or enter 0/],
    [/^Streams/, '65', 'Enter a whole number from 1 to 64.'],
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
