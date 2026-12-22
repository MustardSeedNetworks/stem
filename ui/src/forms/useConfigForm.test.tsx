import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defaultTSNConfig, type TSNConfig, TSNConfigForm } from '../components/TSNConfigForm';
import { useFormSettingsStore } from '../stores/form-settings-store';

/**
 * A form pushes only valid settings, so the page can show a limit that a run
 * would not use: 1 ns typed, and a pass against the 1 ms from before.
 */
describe('a config form and the settings a run uses', () => {
  const setConfig = vi.fn<(config: TSNConfig) => void>();
  const usable = (): boolean => useFormSettingsStore.getState().unusable.size === 0;

  beforeEach(() => {
    setConfig.mockClear();
  });

  function renderForm() {
    return render(
      <TSNConfigForm
        config={defaultTSNConfig}
        setConfig={setConfig}
        selectedTests={['tsn_latency']}
      />,
    );
  }

  async function retype(label: string, value: string): Promise<void> {
    const field = screen.getByLabelText(label);
    await userEvent.clear(field);
    await userEvent.type(field, value);
  }

  it('is not usable while a limit breaks a rule, and is once both limits agree', async () => {
    renderForm();
    expect(usable()).toBe(true);

    // The mean deviation limit is still 100,000 ns, which must not exceed it.
    await retype('Max Latency (ns)', '1');
    expect(await screen.findByText(/Max mean deviation must be/)).toBeInTheDocument();
    expect(usable()).toBe(false);
    expect(setConfig).not.toHaveBeenCalled();

    await retype('Max Mean Deviation (ns)', '1');
    await waitFor(() => expect(usable()).toBe(true));
    expect(setConfig).toHaveBeenLastCalledWith(
      expect.objectContaining({ maxLatencyNs: 1, maxMeanDeviationNs: 1 }),
    );
  });

  it('no longer counts once it leaves the page', async () => {
    const { unmount } = renderForm();
    await retype('Max Latency (ns)', '1');
    await waitFor(() => expect(usable()).toBe(false));

    unmount();
    expect(usable()).toBe(true);
  });
});
