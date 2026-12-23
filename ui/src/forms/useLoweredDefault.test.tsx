import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import {
  defaultPathCheckConfig,
  type PathCheckConfig,
  PathCheckConfigForm,
} from '../components/PathCheckConfigForm';
import { LinkSpeedContext } from '../contexts/LinkSpeedContext';

const show = (mbps: number, config: PathCheckConfig = defaultPathCheckConfig) => {
  const setConfig = vi.fn();
  render(
    <LinkSpeedContext.Provider value={{ mbps }}>
      <PathCheckConfigForm
        config={config}
        setConfig={setConfig}
        selectedTests={['pathcheck_throughput']}
      />
    </LinkSpeedContext.Provider>,
  );
  return { setConfig, target: screen.getAllByRole('spinbutton')[0] as HTMLInputElement };
};

describe('useLoweredDefault', () => {
  it('lowers a default that the link does not carry', async () => {
    const { setConfig, target } = show(10);
    await waitFor(() => expect(target).toHaveValue(9.49));
    await waitFor(() =>
      expect(setConfig).toHaveBeenCalledWith(expect.objectContaining({ targetRateMbps: 9.49 })),
    );
    expect(screen.queryByText(/carries at most/)).toBeNull();
  });

  it('leaves a default that fits', () => {
    expect(show(1000).target).toHaveValue(100);
  });

  it('says a rate that somebody entered is too much, and leaves it', async () => {
    const { target } = show(1000, { ...defaultPathCheckConfig, targetRateMbps: 950 });
    expect(screen.getByText('This link carries at most 949.28 Mbps.')).toBeInTheDocument();
    expect(target).toHaveValue(950);
    await userEvent.clear(target);
    await userEvent.type(target, '949');
    await waitFor(() => expect(screen.queryByText(/carries at most/)).toBeNull());
  });
});
