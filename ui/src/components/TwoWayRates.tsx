/**
 * What both directions of a two-way test did: at the rates entered and, when those
 * did not hold, at the highest ones found that do.
 */
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { failureText } from '../lib/failureText';
import type { Why } from '../types/generated/test-result';

interface Rate {
  mbps: number;
  sentMbps: number;
  deliveredMbps: number;
  sent: number;
  notSent: number;
  received: number;
  lossPct: number;
  /** null: that computer cannot tell. */
  receiverDropped: number | null;
}

interface Course {
  asked: Rate;
  held?: Rate;
}

export interface TwoWayResult {
  up: Course;
  down: Course;
  sharedCapacity: boolean;
  notFound?: Why;
}

export function TwoWayRates({
  result: { up, down, sharedCapacity, notFound },
  failed,
}: {
  result: TwoWayResult;
  /** Otherwise the verdict's own reason says why no rates were found. */
  failed: boolean;
}): ReactElement {
  const { t } = useTranslation('common');
  const heldElsewhere =
    up.held !== undefined &&
    down.held !== undefined &&
    (up.held.mbps !== up.asked.mbps || down.held.mbps !== down.asked.mbps);
  const why = failed ? failureText(undefined, {}, notFound).message : undefined;
  return (
    <div className="stack-sm mt-2">
      <Trial name="asked" up={up.asked} down={down.asked} />
      {heldElsewhere && up.held && down.held ? (
        <Trial name="held" up={up.held} down={down.held} />
      ) : null}
      {why ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.noLowerRates', { why })}</p>
      ) : null}
      {sharedCapacity ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.sharedCapacity')}</p>
      ) : null}
    </div>
  );
}

function Trial({ name, up, down }: { name: 'asked' | 'held'; up: Rate; down: Rate }) {
  const { t } = useTranslation('common');
  return (
    <div className="stack-sm" data-testid={`two-way-${name}`}>
      <p className="text-sm font-medium text-text-primary">{t(`results.twoWay.${name}`)}</p>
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
    ['sent', count(rate.sent)],
    ['notSent', count(rate.notSent)],
    ['arrived', count(rate.received)],
    ['loss', figure(shownLoss(rate.lossPct), '%', 4)],
    [
      'receiverDropped',
      rate.receiverDropped === null ? t('results.twoWay.notKnown') : count(rate.receiverDropped),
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
  | 'sent'
  | 'notSent'
  | 'arrived'
  | 'loss'
  | 'receiverDropped';

/** Rounded up, so that a small loss never reads as none. */
function shownLoss(pct: number): number {
  return Math.max(0, Math.ceil(pct * 1e4 - 1e-9) / 1e4);
}
