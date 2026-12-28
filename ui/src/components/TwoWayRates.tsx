/**
 * What both directions of a two-way test did: at the rates entered and, when those
 * did not hold, at the highest ones found that do.
 */
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { failureText } from '../lib/failureText';
import type { Why } from '../types/generated/test-result';
import { CONFIRM_SECONDS } from './TwoWayConfigForm';

interface Rate {
  /** How long it was measured. */
  seconds: number;
  mbps: number;
  sentMbps: number;
  deliveredMbps: number;
  sent: number;
  notSent: number;
  received: number;
  lossPct: number;
  /** null: that computer cannot tell. */
  receiverDropped: number | null;
  /** null: too few frames arrived. */
  delayGrowthMs: number | null;
}

interface Course {
  asked: Rate;
  held?: Rate;
  /** Held in a trial too short to rest a result on, or no higher rate could be checked after it. */
  unconfirmed?: Rate;
}

export interface TwoWayResult {
  up: Course;
  down: Course;
  sharedCapacity: boolean;
  repeated: number;
  /** Left out when no rates were found. */
  noticedPct?: number;
  notFound?: Why;
}

export function TwoWayRates({
  result: { up, down, sharedCapacity, repeated, noticedPct, notFound },
  failed,
}: {
  result: TwoWayResult;
  /** Otherwise the verdict's own reason says why no rates were found. */
  failed: boolean;
}): ReactElement {
  const { t } = useTranslation('common');
  const locale = useLocale();
  const heldElsewhere =
    up.held !== undefined &&
    down.held !== undefined &&
    (up.held.mbps !== up.asked.mbps || down.held.mbps !== down.asked.mbps);
  const why = failed ? failureText(undefined, {}, notFound).message : undefined;
  return (
    <div className="stack-sm mt-2">
      <Trial id="asked" title={t('results.twoWay.asked')} up={up.asked} down={down.asked} />
      {heldElsewhere && up.held && down.held ? (
        <Trial id="held" title={t('results.twoWay.held')} up={up.held} down={down.held} />
      ) : null}
      {up.unconfirmed && down.unconfirmed ? (
        <Trial
          id="unconfirmed"
          title={t(
            up.unconfirmed.seconds < CONFIRM_SECONDS
              ? 'results.twoWay.unconfirmed'
              : 'results.twoWay.noHigher',
            { seconds: up.unconfirmed.seconds },
          )}
          up={up.unconfirmed}
          down={down.unconfirmed}
        />
      ) : null}
      {why ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.noLowerRates', { why })}</p>
      ) : null}
      {sharedCapacity ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.sharedCapacity')}</p>
      ) : null}
      {noticedPct === undefined ? null : (
        <p className="text-sm text-text-muted">
          {t('results.twoWay.noticed', { pct: roundedUp(noticedPct, 2).toLocaleString(locale) })}
        </p>
      )}
      {repeated > 0 ? (
        <p className="text-sm text-text-muted">
          {t('results.twoWay.repeated', { count: repeated })}
        </p>
      ) : null}
    </div>
  );
}

function Trial({ id, title, up, down }: { id: string; title: string; up: Rate; down: Rate }) {
  const { t } = useTranslation('common');
  return (
    <div className="stack-sm" data-testid={`two-way-${id}`}>
      <p className="text-sm font-medium text-text-primary">{title}</p>
      <div className="grid gap-x-8 gap-y-4 sm:grid-cols-2">
        <Direction title={t('results.twoWay.toReflector')} rate={up} />
        <Direction title={t('results.twoWay.fromReflector')} rate={down} />
      </div>
    </div>
  );
}

function Direction({ title, rate }: { title: string; rate: Rate }) {
  const { t } = useTranslation('common');
  const locale = useLocale();
  const count = (value: number): string => value.toLocaleString(locale);
  const figure = (value: number, unit: string, digits: number): string =>
    `${value.toLocaleString(locale, { maximumFractionDigits: digits })}\u00a0${unit}`;
  const figures: [FigureKey, string][] = [
    ['target', figure(rate.mbps, 'Mbps', 2)],
    ['sentRate', figure(rate.sentMbps, 'Mbps', 2)],
    ['arrivedRate', figure(rate.deliveredMbps, 'Mbps', 2)],
    ['measuredTime', figure(rate.seconds, 's', 0)],
    ['sent', count(rate.sent)],
    ['notSent', count(rate.notSent)],
    ['arrived', count(rate.received)],
    ['loss', figure(roundedUp(rate.lossPct, 4), '%', 4)],
    [
      'receiverDropped',
      rate.receiverDropped === null ? t('results.twoWay.notKnown') : count(rate.receiverDropped),
    ],
    [
      'delayGrowth',
      rate.delayGrowthMs === null
        ? t('results.twoWay.notKnown')
        : figure(Math.round(rate.delayGrowthMs) || 0, 'ms', 0), // Not "-0".
    ],
  ];
  return (
    <section aria-label={title}>
      <p className="text-sm text-text-muted">{title}</p>
      <dl className="divide-y divide-hairline text-sm">
        {figures.map(([key, value]) => (
          <div key={key} className="flex justify-between gap-4 py-1.5">
            <dt className="text-text-secondary">{t(`results.twoWay.${key}`)}</dt>
            <dd className="figure shrink-0 text-right text-text-primary">{value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

type FigureKey =
  | 'target'
  | 'sentRate'
  | 'arrivedRate'
  | 'measuredTime'
  | 'sent'
  | 'notSent'
  | 'arrived'
  | 'loss'
  | 'receiverDropped'
  | 'delayGrowth';

/** So that a small loss never reads as none. */
function roundedUp(pct: number, digits: number): number {
  const scale = 10 ** digits;
  return Math.max(0, Math.ceil(pct * scale - 1e-9) / scale);
}
