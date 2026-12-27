/**
 * The page and the daemon read the same file of ranges and defaults. A form that
 * allowed another value, or started with one, would run another test than the API.
 */
import * as v from 'valibot';
import { afterEach, describe, expect, it } from 'vitest';
import table from '../../../internal/services/modtypes/setting_limits.json';
import { defaultPathCheckConfig } from '../components/PathCheckConfigForm';
import { defaultProbeConfig } from '../components/ProbeConfigForm';
import { defaultRFC2544Config } from '../components/RFC2544ConfigForm';
import { defaultRFC2889Config } from '../components/RFC2889ConfigForm';
import { defaultRFC6349Config } from '../components/RFC6349ConfigForm';
import { defaultTrafficGenConfig } from '../components/TrafficGenConfigForm';
import { defaultTSNConfig } from '../components/TSNConfigForm';
import { defaultTwoWayConfig } from '../components/TwoWayConfigForm';
import { defaultY1564Config } from '../components/Y1564ConfigForm';
import { tests as helpTopics } from '../data/help/tests';
import i18n from '../i18n';
import {
  PathCheckConfigSchema,
  ProbeConfigSchema,
  RFC2544ConfigSchema,
  RFC2889ConfigSchema,
  RFC6349ConfigSchema,
  TrafficGenConfigSchema,
  TSNConfigSchema,
  TwoWayConfigSchema,
  Y1564ConfigSchema,
} from './configs';

const FORMS: Record<keyof typeof table, [schema: v.GenericSchema, config: object]> = {
  rfc2544: [RFC2544ConfigSchema, defaultRFC2544Config],
  rfc2889: [RFC2889ConfigSchema, defaultRFC2889Config],
  rfc6349: [RFC6349ConfigSchema, defaultRFC6349Config],
  pathCheck: [PathCheckConfigSchema, defaultPathCheckConfig],
  y1564: [Y1564ConfigSchema, defaultY1564Config],
  probe: [ProbeConfigSchema, defaultProbeConfig],
  tsn: [TSNConfigSchema, defaultTSNConfig],
  trafficGen: [TrafficGenConfigSchema, defaultTrafficGenConfig],
  twoWay: [TwoWayConfigSchema, defaultTwoWayConfig],
};

interface Limit {
  default?: number;
  min: number;
  max: number;
  whole?: boolean;
  zero?: boolean;
}

const settings = Object.entries(FORMS).flatMap(([block, [schema, config]]) =>
  Object.entries<Limit>(table[block as keyof typeof table]).map(([name, limit]) => ({
    block,
    name,
    schema,
    config: config as Record<string, unknown>,
    limit,
  })),
);

/** What the form says at the field itself; a rule between two fields has its own test. */
function complaints(schema: v.GenericSchema, config: object, name: string): string[] {
  const { issues = [] } = v.safeParse(schema, config);
  return issues
    .filter((issue) => issue.path?.[0]?.key === name && !issue.message.includes('≤'))
    .map((issue) => issue.message);
}

afterEach(() => i18n.changeLanguage('en'));

describe.each(settings)('$block $name', ({ name, schema, config, limit }) => {
  const { min, max, whole, zero } = limit;

  it('allows what the daemon allows', () => {
    for (const value of [min, max, ...(zero ? [0] : [])]) {
      expect(complaints(schema, { ...config, [name]: value }, name)).toEqual([]);
    }
  });

  it('refuses what the daemon refuses, and an empty field', () => {
    const refused = [
      -1,
      max + 1,
      Number.NaN,
      ...(whole ? [min + 0.5] : []),
      ...(min > 0 ? [min / 2] : []),
      ...(min > 0 && !zero ? [0] : []),
    ];
    for (const value of refused) {
      expect(complaints(schema, { ...config, [name]: value }, name)).toHaveLength(1);
    }
  });

  it('starts with the default', () => {
    if (limit.default !== undefined) {
      expect(config[name]).toBe(limit.default);
    }
  });
});

/** What a rate is when the link carries that much. */
const RATE_DEFAULTS: Record<string, number> = {
  'y1564.cir': defaultY1564Config.cir,
  'pathCheck.targetRateMbps': defaultPathCheckConfig.targetRateMbps,
};

const documented = Object.values(helpTopics).flatMap(({ id, parameters }) =>
  (parameters ?? []).flatMap(({ setting, defaultValue }) => {
    const [block = '', name = ''] = setting.split('.');
    const limits: Record<string, Limit> | undefined = table[block as keyof typeof table];
    const usual = limits?.[name]?.default ?? RATE_DEFAULTS[setting];
    return usual === undefined ? [] : [{ id, setting, defaultValue, usual }];
  }),
);

describe('the help', () => {
  it.each(documented)('gives the default of $setting in $id', ({ defaultValue, usual }) => {
    expect(Number(defaultValue)).toBe(usual);
  });
});

describe('the text for a refused number', () => {
  const said = (name: string, value: number): string | undefined =>
    complaints(RFC6349ConfigSchema, { ...defaultRFC6349Config, [name]: value }, name)[0];

  it('gives the range in the language of the page', async () => {
    expect(said('duration', 301)).toBe('Enter a whole number from 1 to 300\u00a0s.');
    expect(said('windowBytes', 100)).toMatch(
      /^Enter a whole number from 4096 .* leave this setting out\.$/,
    );
    await i18n.changeLanguage('es');
    expect(said('duration', 301)).toBe('Introduzca un número entero entre 1 y 300\u00a0s.');
  });
});
