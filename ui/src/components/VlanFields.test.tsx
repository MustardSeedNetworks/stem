/**
 * The VLAN of the tests: what the operator types, what the forms make of it and
 * what is sent and shown.
 */
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { type ReactElement, useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import table from '../../../internal/services/modtypes/test_settings.json';
import { buildTestConfig } from '../hooks/useTestExecution';
import i18n from '../i18n';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { isVlanUnusable, useVlanStore, vlanSettings } from '../stores/vlan-store';
import type { TagResult } from '../types/generated/test-result';
import { defaultPathCheckConfig } from './PathCheckConfigForm';
import { defaultProbeConfig } from './ProbeConfigForm';
import { defaultRFC2544Config, RFC2544ConfigForm } from './RFC2544ConfigForm';
import { defaultRFC2889Config } from './RFC2889ConfigForm';
import { defaultRFC6349Config } from './RFC6349ConfigForm';
import { TagNote } from './TagNote';
import { defaultTrafficGenConfig, TrafficGenConfigForm } from './TrafficGenConfigForm';
import { defaultTSNConfig } from './TSNConfigForm';
import { defaultTwoWayConfig } from './TwoWayConfigForm';
import { VlanFields, VlanNote } from './VlanFields';
import { defaultY1564Config } from './Y1564ConfigForm';

const configs = {
  rfc2544: defaultRFC2544Config,
  rfc2889: defaultRFC2889Config,
  pathCheck: defaultPathCheckConfig,
  rfc6349: defaultRFC6349Config,
  y1564: defaultY1564Config,
  probe: defaultProbeConfig,
  tsn: defaultTSNConfig,
  trafficGen: defaultTrafficGenConfig,
  twoWay: defaultTwoWayConfig,
};
const none = { id: '', priority: 0, source: '', taggedSizes: new Set<string>() };
// A form checks a changed size without waiting for it, so what follows is waited for here.
const setVlan = (id: string): Promise<void> => act(async () => useVlanStore.setState({ id }));

beforeEach(() => useVlanStore.setState(none));

describe('the VLAN that is sent', () => {
  it.each(Object.entries(table))('is what %s uses', (testType, settings) => {
    const vlan = { id: ' 100 ', priority: 5, source: ' 192.0.2.9 ' };
    const [block] = Object.values(buildTestConfig(testType, { ...configs, vlan }) ?? {});
    const sent = Object.entries(block as object).filter(([name]) => name.startsWith('vlan'));

    expect(Object.fromEntries(sent)).toEqual(
      (settings as string[]).includes('vlanId')
        ? { vlanId: 100, vlanPriority: 5, vlanSource: '192.0.2.9' }
        : {},
    );
  });

  it('is nothing without an ID, whatever was typed beside it before', () => {
    expect(vlanSettings({ id: '', priority: 5, source: '192.0.2.9' })).toEqual({});
  });

  it.each([
    ['', '', false],
    ['', 'nonsense', false],
    ['1', '', false],
    ['4094', '192.0.2.9', false],
    ['0', '', true],
    ['4095', '', true],
    ['1.5', '', true],
    ['blue', '', true],
    ['100', '192.0.2', true],
    ['100', '192.0.2.256', true],
  ])('with ID %j and address %j blocks Run: %s', (id, source, blocks) => {
    expect(isVlanUnusable({ id, priority: 0, source })).toBe(blocks);
  });
});

describe('the fields', () => {
  it('ask for the priority and the address only with an ID, and say what is wrong', async () => {
    render(<VlanFields />);
    expect(screen.queryByTestId('vlan-source-input')).not.toBeInTheDocument();

    await userEvent.type(screen.getByTestId('vlan-id-input'), '4095');
    await userEvent.type(screen.getByTestId('vlan-source-input'), '192.0.2');

    expect(screen.getByText('Enter a VLAN ID from 1 to 4094.')).toBeInTheDocument();
    expect(screen.getByText('Enter an IPv4 address such as 192.0.2.10.')).toBeInTheDocument();
  });

  it('name the tests that the VLAN does not reach', async () => {
    const { rerender } = render(<VlanNote tests={['udp_probe']} />);
    expect(screen.queryByTestId('vlan-note')).not.toBeInTheDocument();
    await setVlan('100');
    expect(screen.getByTestId('vlan-note')).not.toHaveTextContent('Not on the VLAN');
    rerender(<VlanNote tests={['udp_probe', 'rfc6349_throughput']} />);
    expect(screen.getByTestId('vlan-note')).toHaveTextContent(
      'Not on the VLAN: rfc6349_throughput',
    );
  });
});

function Sweep({ onConfig }: { onConfig: (sizes: number[]) => void }): ReactElement {
  const [config, setConfig] = useState(defaultRFC2544Config);
  return (
    <RFC2544ConfigForm
      config={config}
      setConfig={(next) => {
        setConfig(next);
        onConfig([...next.frameSizes, ...(next.imix ?? []).map(({ size }) => size)]);
      }}
      selectedTests={['rfc2544_throughput']}
    />
  );
}

/** A page that keeps the settings of a form while it is closed. */
function TrafficPage({ open, seen }: { open: boolean; seen: number[] }): ReactElement | null {
  const [config, setConfig] = useState({ ...defaultTrafficGenConfig, frameSize: 1518 });
  if (!open) return null;
  return (
    <TrafficGenConfigForm
      config={config}
      setConfig={(next) => {
        setConfig(next);
        seen.push(next.frameSize);
      }}
      selectedTests={['custom_stream']}
    />
  );
}

describe('the frame sizes with a VLAN', () => {
  it('make room for the tag, and go back without one', async () => {
    const sizes = vi.fn();
    render(<Sweep onConfig={sizes} />);
    await userEvent.click(screen.getByTestId('imix-toggle'));

    await setVlan('100');
    await vi.waitFor(() =>
      expect(sizes).toHaveBeenLastCalledWith([68, 128, 256, 512, 1024, 1280, 1522, 68, 570, 1522]),
    );
    expect(screen.getByTestId('rfc2544-frame-size-1522')).toBeInTheDocument();
    expect(screen.queryByTestId('rfc2544-frame-size-1518')).not.toBeInTheDocument();

    await setVlan('');
    await vi.waitFor(() =>
      expect(sizes).toHaveBeenLastCalledWith([64, 128, 256, 512, 1024, 1280, 1518, 64, 570, 1518]),
    );
    expect(screen.queryByTestId('rfc2544-frame-size-1522')).not.toBeInTheDocument();
  });

  it('keep a mix without room for the tag from running', async () => {
    await setVlan('100');
    render(<Sweep onConfig={vi.fn()} />);
    await userEvent.click(screen.getByTestId('imix-toggle'));
    const size = screen.getByTestId('imix-size-0');
    await userEvent.clear(size);
    await userEvent.type(size, '66');

    expect(screen.getByText('Frame sizes must be 68 to 9216 bytes.')).toBeInTheDocument();
    await vi.waitFor(() => expect(useFormSettingsStore.getState().unusable.size).toBe(1));
  });

  it('that somebody typed stay as they are when the form is opened again', async () => {
    const setConfig = vi.fn();
    const imix = [
      { size: 64, weight: 1 },
      { size: 68, weight: 1 },
      { size: 1522, weight: 1 },
    ];
    const open = (): ReturnType<typeof render> =>
      render(
        <RFC2544ConfigForm
          config={{ ...defaultRFC2544Config, imix }}
          setConfig={setConfig}
          selectedTests={['rfc2544_throughput']}
        />,
      );
    const form = open();
    await act(async () => form.unmount());
    open();
    expect(screen.getByTestId('imix-size-1')).toHaveValue(68);
    expect(screen.getByTestId('imix-size-2')).toHaveValue(1522);
    expect(setConfig).not.toHaveBeenCalled();
  });

  it('of 1518 stay as they are with a VLAN too, once somebody chose them', async () => {
    await setVlan('100');
    useVlanStore.getState().setSizesTagged('TrafficGen', true);
    const setConfig = vi.fn();
    await act(async () => {
      render(
        <TrafficGenConfigForm
          config={{ ...defaultTrafficGenConfig, frameSize: 1518 }}
          setConfig={setConfig}
          selectedTests={['custom_stream']}
        />,
      );
    });
    expect(setConfig).not.toHaveBeenCalled();
  });

  it('are changed once for a form that was closed when the VLAN was set', async () => {
    const seen: number[] = [];
    const { rerender } = render(<TrafficPage open={false} seen={seen} />);
    await setVlan('100');
    await act(async () => rerender(<TrafficPage open={true} seen={seen} />));
    await vi.waitFor(() => expect(seen).toContain(1522));
    await act(async () => rerender(<TrafficPage open={false} seen={seen} />));
    const before = seen.length;
    await act(async () => rerender(<TrafficPage open={true} seen={seen} />));
    expect(new Set(seen)).toEqual(new Set([1522]));
    expect(seen).toHaveLength(before);
  });

  it('are changed when the form opens with a VLAN set', async () => {
    await setVlan('100');
    const setConfig = vi.fn();
    await act(async () => {
      render(
        <TrafficGenConfigForm
          config={{ ...defaultTrafficGenConfig, frameSize: 1518 }}
          setConfig={setConfig}
          selectedTests={['custom_stream']}
        />,
      );
    });
    await vi.waitFor(() =>
      expect(setConfig).toHaveBeenLastCalledWith(expect.objectContaining({ frameSize: 1522 })),
    );
  });
});

describe('the tag of the answers', () => {
  const sent = { id: 100, priority: 5 };
  const cases: [string, TagResult, string][] = [
    [
      'kept',
      { sent, compared: 9, changed: 0, limit: { state: 'met' } },
      'VLAN 100, priority 5: all 9 frames came back with the same tag.',
    ],
    [
      'removed',
      { sent, compared: 9, changed: 4, limit: { state: 'notMet' } },
      'VLAN 100, priority 5: 4 of 9 frames came back without a VLAN tag.',
    ],
    [
      'changed by nobody knows whom',
      {
        sent,
        compared: 9,
        changed: 9,
        cameBack: { id: 100, priority: 0 },
        limit: { state: 'notJudged', reason: 'farEndUnknown' },
      },
      'VLAN 100, priority 5: 9 of 9 frames came back with VLAN 100, priority 0. It is not known whether the far end keeps VLAN tags, so this is not judged.',
    ],
    [
      'back with a second tag',
      {
        sent,
        compared: 9,
        changed: 9,
        cameBack: { id: 5, priority: 0, service: true },
        cameBackInner: sent,
        limit: { state: 'notMet' },
      },
      'VLAN 100, priority 5: 9 of 9 frames came back with two tags: service VLAN 5, priority 0, then VLAN 100, priority 5.',
    ],
    [
      'in no answer',
      { sent, compared: 0, changed: 0, limit: { state: 'notJudged', reason: 'notMeasured' } },
      'VLAN 100, priority 5: no frame came back whose tag could be compared.',
    ],
  ];
  it.each(cases)('is shown when %s', async (_, tag, text) => {
    await i18n.changeLanguage('en');
    render(<TagNote tag={tag} />);
    expect(screen.getByTestId('vlan-result')).toHaveTextContent(text);
  });

  it('is not mentioned without a VLAN', () => {
    const { container } = render(<TagNote tag={undefined} />);
    expect(container).toBeEmptyDOMElement();
  });
});
