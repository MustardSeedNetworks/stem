/**
 * A form shows exactly the settings its selected tests use: one it hides is run
 * with unseen (the MEF tests did that), and one without effect misleads.
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { type ReactElement, useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import table from '../../../internal/services/modtypes/test_settings.json';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { defaultPathCheckConfig, PathCheckConfigForm } from './PathCheckConfigForm';
import { defaultProbeConfig, ProbeConfigForm } from './ProbeConfigForm';
import { defaultRFC2544Config, RFC2544ConfigForm } from './RFC2544ConfigForm';
import { defaultRFC2889Config, RFC2889ConfigForm } from './RFC2889ConfigForm';
import { defaultRFC6349Config, RFC6349ConfigForm } from './RFC6349ConfigForm';
import { defaultTrafficGenConfig, TrafficGenConfigForm } from './TrafficGenConfigForm';
import { defaultTSNConfig, TSNConfigForm } from './TSNConfigForm';
import { defaultTwoWayConfig, TwoWayConfigForm } from './TwoWayConfigForm';
import { defaultY1564Config, Y1564ConfigForm } from './Y1564ConfigForm';

type FormFor = (selectedTests: string[]) => ReactElement;

const setConfig = vi.fn();
const FORMS: [prefix: string, form: FormFor][] = [
  [
    'rfc2544',
    (s) => (
      <RFC2544ConfigForm config={defaultRFC2544Config} setConfig={setConfig} selectedTests={s} />
    ),
  ],
  [
    'rfc2889',
    (s) => (
      <RFC2889ConfigForm config={defaultRFC2889Config} setConfig={setConfig} selectedTests={s} />
    ),
  ],
  [
    'pathcheck',
    (s) => (
      <PathCheckConfigForm
        config={defaultPathCheckConfig}
        setConfig={setConfig}
        selectedTests={s}
      />
    ),
  ],
  [
    'rfc6349',
    (s) => (
      <RFC6349ConfigForm config={defaultRFC6349Config} setConfig={setConfig} selectedTests={s} />
    ),
  ],
  [
    'y1564',
    (s) => <Y1564ConfigForm config={defaultY1564Config} setConfig={setConfig} selectedTests={s} />,
  ],
  [
    'mef',
    (s) => <Y1564ConfigForm config={defaultY1564Config} setConfig={setConfig} selectedTests={s} />,
  ],
  [
    'two_way',
    (s) => (
      <TwoWayConfigForm config={defaultTwoWayConfig} setConfig={setConfig} selectedTests={s} />
    ),
  ],
  [
    'udp_probe',
    (s) => <ProbeConfigForm config={defaultProbeConfig} setConfig={setConfig} selectedTests={s} />,
  ],
  [
    'tsn',
    (s) => <TSNConfigForm config={defaultTSNConfig} setConfig={setConfig} selectedTests={s} />,
  ],
  [
    'custom_stream',
    (s) => (
      <TrafficGenConfigForm
        config={defaultTrafficGenConfig}
        setConfig={setConfig}
        selectedTests={s}
      />
    ),
  ],
];

/** The settings on the page. Those that are no named input have their own mark. */
function shownSettings(container: HTMLElement): string[] {
  const names = [...container.querySelectorAll('[name]')].map((input) =>
    input.getAttribute('name'),
  );
  const marked: [string, Element | null][] = [
    ['frameSizes', screen.queryByRole('group', { name: 'Frame Sizes' })],
    ['policing', screen.queryByRole('checkbox', { name: /policer/ })],
    ['imix', screen.queryByTestId('imix-toggle')],
    ['emix', screen.queryByTestId('emix-toggle')],
  ];
  for (const [setting, element] of marked) if (element) names.push(setting);
  return [...new Set(names.filter((name) => name !== null))].sort();
}

describe('the settings a form shows', () => {
  it.each(Object.entries(table))('are those %s uses', (test, settings) => {
    const form = FORMS.find(([prefix]) => test.startsWith(prefix))?.[1];
    if (!form) throw new Error(`no form for ${test}`);
    const { container } = render(form([test]));

    // The VLAN and the DSCP value are set once for all tests, in the run controls.
    const inForm = settings.filter((name) => !name.startsWith('vlan') && name !== 'dscp');
    expect(shownSettings(container)).toEqual(inForm.sort());
  });

  // The selection is one list over all pages, and names such as duration recur.
  it('do not depend on tests selected on another page', () => {
    const { container } = render(
      <RFC2544ConfigForm
        config={defaultRFC2544Config}
        setConfig={setConfig}
        selectedTests={['rfc2544_back_to_back', 'tsn_latency', 'y1564_config']}
      />,
    );
    expect(shownSettings(container)).toEqual(['frameSizes', 'trials']);
    expect(screen.queryByText(/^Duration:/)).not.toBeInTheDocument();
  });
});

function Switching(): ReactElement {
  const [config, setAccepted] = useState(defaultRFC2544Config);
  const [tests, setTests] = useState(['rfc2544_latency']);
  return (
    <>
      <button type="button" onClick={() => setTests(['rfc2544_back_to_back'])}>
        switch
      </button>
      <RFC2544ConfigForm config={config} setConfig={setAccepted} selectedTests={tests} />
    </>
  );
}

it('does not block Run for a refused value in a field that is hidden now', async () => {
  render(<Switching />);
  const blocked = (): number => useFormSettingsStore.getState().unusable.size;
  await userEvent.clear(screen.getByLabelText(/Duration per Test/));
  await vi.waitFor(() => expect(blocked()).toBe(1));

  await userEvent.click(screen.getByRole('button', { name: 'switch' }));

  await vi.waitFor(() => expect(blocked()).toBe(0));
});
