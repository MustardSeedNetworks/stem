import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { type ReactElement, useState } from 'react';
import { describe, expect, it } from 'vitest';
import { LinkSpeedContext } from '../contexts/LinkSpeedContext';
import i18n from '../i18n';
import { defaultTwoWayConfig, TwoWayConfigForm } from './TwoWayConfigForm';

function Page({ mbps }: { mbps: number }): ReactElement {
  const [config, setConfig] = useState(defaultTwoWayConfig);
  return (
    <LinkSpeedContext.Provider value={{ mbps }}>
      <output data-testid="config">{JSON.stringify(config)}</output>
      <TwoWayConfigForm
        config={config}
        setConfig={setConfig}
        selectedTests={['two_way_throughput']}
      />
    </LinkSpeedContext.Provider>
  );
}

const config = () => JSON.parse(screen.getByTestId('config').textContent ?? '');

const enter = async (label: string, value: string): Promise<void> => {
  const field = screen.getByLabelText(label);
  await userEvent.clear(field);
  await userEvent.type(field, value);
};

describe('TwoWayConfigForm', () => {
  it('keeps a rate and an allowed loss for each direction', async () => {
    render(<Page mbps={1000} />);
    await enter('Rate to the reflector (Mbps)', '20.5');
    await enter('Rate from the reflector (Mbps)', '250');
    await enter('Allowed loss to the reflector (%)', '0.1');
    await enter('Allowed loss from the reflector (%)', '2');
    await enter('Duration of each trial (s)', '30');
    await userEvent.selectOptions(screen.getByLabelText('Frame size'), '512');
    await waitFor(() =>
      expect(config()).toEqual({
        upMbps: 20.5,
        downMbps: 250,
        maxLossUpPct: 0.1,
        maxLossDownPct: 2,
        frameSize: 512,
        duration: 30,
      }),
    );
  });

  it('says at the direction concerned that its rate does not fit the link', async () => {
    render(<Page mbps={1000} />);
    await enter('Rate from the reflector (Mbps)', '990');
    const down = screen.getByLabelText('Rate from the reflector (Mbps)');
    await waitFor(() =>
      expect(down).toHaveAccessibleDescription(/This link carries at most 986\.99 Mbps\./),
    );
    expect(screen.getByLabelText('Rate to the reflector (Mbps)')).toBeValid();
  });

  it('starts both directions at what a slow link carries', async () => {
    render(<Page mbps={10} />);
    await waitFor(() => expect(config()).toMatchObject({ upMbps: 9.86, downMbps: 9.86 }));
  });

  it('says how long a run can take', () => {
    render(<Page mbps={1000} />);
    expect(screen.getByText(/up to an hour/)).toBeVisible();
  });

  it('says before the start that shorter trials are followed by one of 60 seconds', async () => {
    render(<Page mbps={1000} />);
    const confirms = /checked in trials of 60 seconds, which take about 70 seconds each/;
    expect(screen.queryByText(confirms)).toBeNull();
    await enter('Duration of each trial (s)', '59');
    expect(await screen.findByText(confirms)).toBeVisible();
    await act(() => i18n.changeLanguage('es'));
    expect(screen.getByText(/después con ensayos de 60 segundos/)).toBeVisible();
    await act(() => i18n.changeLanguage('en'));
    await enter('Duration of each trial (s)', '60');
    await waitFor(() => expect(screen.queryByText(confirms)).toBeNull());
  });
});
