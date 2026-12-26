import * as v from 'valibot';
import table from '../../../internal/services/modtypes/setting_limits.json';
import i18n from '../i18n';

type Table = typeof table;

interface Limit {
  min: number;
  max: number;
  whole?: boolean;
  unit?: string;
  /** 0, although below min, turns the setting off. */
  zero?: boolean;
}

const isAllowed = (value: number, { min, max, whole, zero }: Limit): boolean =>
  (value === 0 && zero === true) ||
  (value >= min && value <= max && (!whole || Number.isInteger(value)));

function rangeText({ min, max, whole, unit, zero }: Limit): string {
  const range = { lowest: min, highest: max, unit: unit ? `\u00a0${unit}` : '' };
  const text = whole
    ? i18n.t('settings:testConfig.range.whole', range)
    : i18n.t('settings:testConfig.range.number', range);
  return zero ? `${text} ${i18n.t('settings:testConfig.range.orZero')}` : text;
}

const limitedNumber = (limit: Limit) => {
  const message = () => rangeText(limit);
  // An emptied field is NaN, which is no number either.
  return v.pipe(
    v.number(message),
    v.check((value) => isAllowed(value, limit), message),
  );
};

/** A schema for each number of the block, with the range that the daemon allows. */
export function limitedNumbers<Block extends keyof Table>(
  block: Block,
): Record<keyof Table[Block], ReturnType<typeof limitedNumber>> {
  const limits: [string, Limit][] = Object.entries(table[block]);
  return Object.fromEntries(limits.map(([name, limit]) => [name, limitedNumber(limit)])) as Record<
    keyof Table[Block],
    ReturnType<typeof limitedNumber>
  >;
}
