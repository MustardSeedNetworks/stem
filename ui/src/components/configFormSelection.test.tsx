/**
 * A module page renders every form it has; each form decides from the selected
 * tests whether it applies. A form that showed anyway would offer settings that
 * no selected test uses.
 */
import { render, screen } from '@testing-library/react';
import type { ReactElement } from 'react';
import { describe, expect, it } from 'vitest';
import { defaultPathCheckConfig, PathCheckConfigForm } from './PathCheckConfigForm';
import { defaultProbeConfig, ProbeConfigForm } from './ProbeConfigForm';
import { defaultRFC2544Config, RFC2544ConfigForm } from './RFC2544ConfigForm';
import { defaultRFC2889Config, RFC2889ConfigForm } from './RFC2889ConfigForm';
import { defaultTSNConfig, TSNConfigForm } from './TSNConfigForm';
import { defaultY1564Config, Y1564ConfigForm } from './Y1564ConfigForm';

const ignore = (): void => {};

const forms: [string, string, (selected: string[]) => ReactElement][] = [
  [
    'RFC 2544',
    'rfc2544_throughput',
    (s) => <RFC2544ConfigForm config={defaultRFC2544Config} setConfig={ignore} selectedTests={s} />,
  ],
  [
    'RFC 2889',
    'rfc2889_forwarding',
    (s) => <RFC2889ConfigForm config={defaultRFC2889Config} setConfig={ignore} selectedTests={s} />,
  ],
  [
    'UDP probe',
    'udp_probe',
    (s) => <ProbeConfigForm config={defaultProbeConfig} setConfig={ignore} selectedTests={s} />,
  ],
  [
    'path check',
    'pathcheck_throughput',
    (s) => (
      <PathCheckConfigForm config={defaultPathCheckConfig} setConfig={ignore} selectedTests={s} />
    ),
  ],
  [
    'TSN',
    'tsn_latency',
    (s) => <TSNConfigForm config={defaultTSNConfig} setConfig={ignore} selectedTests={s} />,
  ],
  [
    'Y.1564',
    'y1564_config',
    (s) => <Y1564ConfigForm config={defaultY1564Config} setConfig={ignore} selectedTests={s} />,
  ],
];

describe('a config form and the selected tests', () => {
  it.each(forms)('shows the %s form for its own test only', (_name, own, form) => {
    const { container, rerender } = render(form(['custom_stream']));
    expect(container).toBeEmptyDOMElement();

    rerender(form(['custom_stream', own]));
    expect(container).not.toBeEmptyDOMElement();
  });
});

describe('the TSN summary', () => {
  it.each([
    [250, '250 ns'],
    [1_500, '1.5 us'],
    [2_000_000, '2.0 ms'],
    [1_200_000_000, '1.2 s'],
  ])('gives a limit of %i ns as %s', (maxLatencyNs, shown) => {
    render(
      <TSNConfigForm
        config={{ ...defaultTSNConfig, maxLatencyNs }}
        setConfig={ignore}
        selectedTests={['tsn_latency']}
      />,
    );
    expect(screen.getByText(`≤${shown} latency`, { exact: false })).toBeInTheDocument();
  });
});

describe('the RFC 2544 summary', () => {
  it('names every selected test, and leaves out what the run does not have', () => {
    render(
      <RFC2544ConfigForm
        config={{ ...defaultRFC2544Config, frameSizes: [], warmup: 0 }}
        setConfig={ignore}
        selectedTests={['rfc2544_system_recovery', 'rfc2544_reset']}
      />,
    );
    expect(screen.getByText(/System Recovery, Reset/)).toBeInTheDocument();
    expect(screen.getByText(/s a trial$/)).toBeInTheDocument();
    expect(screen.queryByText(/^Frame sizes:/)).not.toBeInTheDocument();
  });
});
