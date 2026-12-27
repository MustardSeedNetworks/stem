/**
 * Each standard's picker on its module page: ticking a test shows the
 * standard's form, the count in the header follows the ticks, and unticking
 * the last one takes the form away. Driven through a stateful harness so each
 * tick re-renders the form with a new selection, the way the page does.
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { type ComponentType, type ReactElement, useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { defaultPathCheckConfig, type PathCheckConfig } from '../PathCheckConfigForm';
import { defaultProbeConfig, type ProbeConfig } from '../ProbeConfigForm';
import { defaultRFC2544Config, type RFC2544Config } from '../RFC2544ConfigForm';
import { defaultRFC2889Config, type RFC2889Config } from '../RFC2889ConfigForm';
import { defaultRFC6349Config, type RFC6349Config } from '../RFC6349ConfigForm';
import { defaultTrafficGenConfig, type TrafficGenConfig } from '../TrafficGenConfigForm';
import { defaultTSNConfig, type TSNConfig } from '../TSNConfigForm';
import { defaultTwoWayConfig, type TwoWayConfig } from '../TwoWayConfigForm';
import { defaultY1564Config, type Y1564Config } from '../Y1564ConfigForm';
import { MEFSection } from './MEFSection';
import { PathCheckSection } from './PathCheckSection';
import { ProbeSection } from './ProbeSection';
import { RFC2544Section } from './RFC2544Section';
import { RFC2889Section } from './RFC2889Section';
import { RFC6349Section } from './RFC6349Section';
import { TrafficGenSection } from './TrafficGenSection';
import { TSNSection } from './TSNSection';
import { TwoWaySection } from './TwoWaySection';
import type { TestSectionProps } from './types';
import { Y1564Section } from './Y1564Section';

interface PickerProps<C> extends TestSectionProps {
  config: C;
  onConfigChange: (config: C) => void;
}

/** Holds the selection and the config the way the page's store does. */
function harness<C>(Picker: ComponentType<PickerProps<C>>, initial: C): () => ReactElement {
  return function Harness(): ReactElement {
    const [selectedTests, setSelectedTests] = useState<string[]>([]);
    const [config, setConfig] = useState<C>(initial);
    return (
      <>
        <output data-testid="harness-config">{JSON.stringify(config)}</output>
        <Picker
          selectedTests={selectedTests}
          onToggleTest={(id): void =>
            setSelectedTests((prev) =>
              prev.includes(id) ? prev.filter((t) => t !== id) : [...prev, id],
            )
          }
          config={config}
          onConfigChange={setConfig}
        />
      </>
    );
  };
}

const cases = [
  {
    name: 'RFC 2544',
    Harness: harness<RFC2544Config>(RFC2544Section, defaultRFC2544Config),
    picker: 'rfc2544',
    form: 'rfc2544-config-form',
    ids: [
      'rfc2544_throughput',
      'rfc2544_latency',
      'rfc2544_frame_loss',
      'rfc2544_back_to_back',
      'rfc2544_system_recovery',
      'rfc2544_reset',
    ],
  },
  {
    name: 'Y.1564',
    Harness: harness<Y1564Config>(Y1564Section, defaultY1564Config),
    picker: 'y1564',
    form: 'y1564-config-form',
    ids: ['y1564_config', 'y1564_perf', 'y1564'],
  },
  {
    name: 'Traffic generator',
    Harness: harness<TrafficGenConfig>(TrafficGenSection, defaultTrafficGenConfig),
    picker: 'trafficgen',
    form: 'trafficgen-config-form',
    ids: ['custom_stream'],
  },
  {
    name: 'UDP probe',
    Harness: harness<ProbeConfig>(ProbeSection, defaultProbeConfig),
    picker: 'probe',
    form: 'probe-config-form',
    ids: ['udp_probe'],
  },
  {
    name: 'RFC 2889',
    Harness: harness<RFC2889Config>(RFC2889Section, defaultRFC2889Config),
    picker: 'rfc2889',
    form: 'rfc2889-config-form',
    ids: ['rfc2889_forwarding', 'rfc2889_broadcast'],
  },
  {
    name: 'RFC 6349',
    Harness: harness<RFC6349Config>(RFC6349Section, defaultRFC6349Config),
    picker: 'rfc6349',
    form: 'rfc6349-config-form',
    ids: ['rfc6349_throughput'],
  },
  {
    name: 'Path checks',
    Harness: harness<PathCheckConfig>(PathCheckSection, defaultPathCheckConfig),
    picker: 'pathCheck',
    form: 'pathcheck-config-form',
    ids: ['pathcheck_throughput', 'pathcheck_rtt'],
  },
  {
    name: 'TSN',
    Harness: harness<TSNConfig>(TSNSection, defaultTSNConfig),
    picker: 'tsn',
    form: 'tsn-config-form',
    ids: ['tsn_latency'],
  },
  {
    name: 'Two-way',
    Harness: harness<TwoWayConfig>(TwoWaySection, defaultTwoWayConfig),
    picker: 'two-way',
    form: 'two-way-config-form',
    ids: ['two_way_throughput'],
  },
] as const;

afterEach(cleanup);

const tick = (id: string): void => {
  fireEvent.click(screen.getByTestId(`test-checkbox-${id}`));
};

describe.each(cases)('$name picker', ({ Harness, picker, form, ids }) => {
  it('shows the form once a test is ticked and drops it when the last is unticked', () => {
    render(<Harness />);
    expect(screen.queryByTestId(form)).toBeNull();

    for (const id of ids) {
      tick(id);
      expect(screen.getByTestId(form)).toBeInTheDocument();
    }
    for (const id of ids) {
      expect(screen.getByTestId(form)).toBeInTheDocument();
      tick(id);
    }
    expect(screen.queryByTestId(form)).toBeNull();
  });

  it('names every test it offers with its own checkbox', () => {
    render(<Harness />);
    const boxes = screen
      .getByTestId(`test-picker-${picker}`)
      .querySelectorAll('[data-testid^="test-checkbox-"]');
    expect([...boxes].map((box) => box.getAttribute('data-testid'))).toEqual(
      ids.map((id) => `test-checkbox-${id}`),
    );
  });

  it('keeps an edited field through later ticks', async () => {
    render(<Harness />);
    for (const id of ids) {
      tick(id);
    }
    const field = screen.getByTestId(form).querySelector<HTMLInputElement>('input[type="number"]');
    expect(field, 'form has a numeric field').not.toBeNull();
    const input = field as HTMLInputElement;
    fireEvent.change(input, { target: { value: '7' } });
    // The form hands a validated value to the page's config asynchronously.
    await waitFor(() =>
      expect(screen.getByTestId('harness-config')).toHaveTextContent(`"${input.name}":7`),
    );
    tick(ids[0]);
    tick(ids[0]);
    expect(
      screen.getByTestId(form).querySelector<HTMLInputElement>('input[type="number"]')?.value,
    ).toBe('7');
  });
});

function MEFHarness(): ReactElement {
  const [selectedTests, setSelectedTests] = useState<string[]>([]);
  return (
    <MEFSection
      selectedTests={selectedTests}
      onToggleTest={(id): void =>
        setSelectedTests((prev) =>
          prev.includes(id) ? prev.filter((t) => t !== id) : [...prev, id],
        )
      }
    />
  );
}

describe('MEF picker', () => {
  it('offers the three MEF tests and counts the ticked ones', () => {
    render(<MEFHarness />);
    const picker = screen.getByTestId('test-picker-mef');
    expect(picker).toHaveTextContent('0/3');
    tick('mef_config');
    tick('mef');
    expect(picker).toHaveTextContent('2/3');
    tick('mef');
    expect(picker).toHaveTextContent('1/3');
  });
});
