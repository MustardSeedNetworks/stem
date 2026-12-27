/** The DSCP value of the tests: what is typed, what is sent and what is shown. */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import table from '../../../internal/services/modtypes/test_settings.json';
import { buildTestConfig } from '../hooks/useTestExecution';
import i18n from '../i18n';
import { dscpSettings, isDscpUnusable, useDscpStore } from '../stores/dscp-store';
import type { DSCPResult } from '../types/generated/test-result';
import { DscpField, DscpNote } from './DscpField';
import { DscpResultNote } from './DscpResultNote';
import { defaultPathCheckConfig } from './PathCheckConfigForm';
import { defaultProbeConfig } from './ProbeConfigForm';
import { defaultRFC2544Config } from './RFC2544ConfigForm';
import { defaultRFC2889Config } from './RFC2889ConfigForm';
import { defaultRFC6349Config } from './RFC6349ConfigForm';
import { defaultTrafficGenConfig } from './TrafficGenConfigForm';
import { defaultTSNConfig } from './TSNConfigForm';
import { defaultTwoWayConfig } from './TwoWayConfigForm';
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

beforeEach(async () => {
  useDscpStore.setState({ value: '' });
  await i18n.changeLanguage('en');
});

describe('the DSCP value that is sent', () => {
  it.each(Object.entries(table))('is what %s uses', (testType, settings) => {
    const [block] = Object.values(buildTestConfig(testType, { ...configs, dscp: ' 46 ' }) ?? {});
    expect((block as { dscp?: number }).dscp).toBe(
      (settings as string[]).includes('dscp') ? 46 : undefined,
    );
  });

  it.each([
    ['', {}, false],
    ['0', { dscp: 0 }, false],
    ['63', { dscp: 63 }, false],
    ['64', {}, true],
    ['-1', {}, true],
    ['EF', {}, true],
  ])('of %j is %j and blocks Run: %s', (typed, sent, blocks) => {
    expect(dscpSettings(typed)).toEqual(sent);
    expect(isDscpUnusable(typed)).toBe(blocks);
  });
});

describe('the field', () => {
  it('says that the tests run over IPv4, what is wrong and which test it does not reach', async () => {
    render(
      <>
        <DscpField />
        <DscpNote tests={['rfc2544_throughput', 'rfc6349_throughput']} />
      </>,
    );
    expect(screen.getByText(/IPv4 only/)).toBeVisible();
    expect(screen.queryByTestId('dscp-note')).toBeNull();
    await userEvent.type(screen.getByTestId('dscp-input'), '64');
    expect(screen.getByText('Enter a DSCP value from 0 to 63.')).toBeVisible();
    expect(screen.getByTestId('dscp-note')).toHaveTextContent('rfc6349_throughput');
    expect(screen.getByTestId('dscp-note')).not.toHaveTextContent('rfc2544_throughput');
  });
});

describe('the value of the answers', () => {
  const unknown = { state: 'notJudged', reason: 'farEndUnknown' } as const;
  const cases: [string, DSCPResult, string][] = [
    [
      'kept',
      { sent: 46, compared: 9, changed: 0, limit: { state: 'met' } },
      'DSCP 46: all 9 frames came back with the same value.',
    ],
    [
      'changed',
      {
        sent: 46,
        compared: 9,
        changed: 9,
        cameBack: [{ value: 0, frames: 9 }],
        limit: unknown,
      },
      'DSCP 46: 9 of 9 frames came back with 0. The value may have changed in either direction. It is not known whether the far end keeps',
    ],
    [
      'changed to several',
      {
        sent: 46,
        compared: 9,
        changed: 7,
        cameBack: [
          { value: 0, frames: 5 },
          { value: 8, frames: 2 },
        ],
        limit: { state: 'notMet' },
      },
      'DSCP 46: 7 of 9 frames came back with another value, most often 0 (5 frames). The value may have changed in either direction.',
    ],
    [
      'silent',
      { sent: 46, compared: 0, changed: 0, limit: { state: 'notJudged', reason: 'notMeasured' } },
      'DSCP 46: no frame came back whose value could be compared.',
    ],
  ];
  it.each(cases)('is shown when %s', (_, dscp, text) => {
    render(<DscpResultNote dscp={dscp} />);
    expect(screen.getByTestId('dscp-result')).toHaveTextContent(text);
  });

  it('is not mentioned when none was chosen', () => {
    const { container } = render(<DscpResultNote dscp={undefined} />);
    expect(container).toBeEmptyDOMElement();
  });
});
