/**
 * TwoWayConfigForm Component
 *
 * A rate and an allowed loss for each direction of the two-way test.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import { EXTENDED_FRAME_SIZE_OPTIONS } from '../forms/frameSizes';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { useLoweredDefault } from '../forms/useLoweredDefault';
import { highestFrameMbps, isAbove, shownMbps } from '../lib/linkLimits';
import { hasGroupTests } from '../lib/testGroups';
import { TwoWayConfigSchema } from '../schemas/configs';
import { NumberSelectField } from './ConfigFormFields';
import { RateLimit } from './RateLimit';

export interface TwoWayConfig {
  upMbps: number;
  downMbps: number;
  maxLossUpPct: number;
  maxLossDownPct: number;
  frameSize: number;
  duration: number;
}

export const defaultTwoWayConfig: TwoWayConfig = {
  upMbps: 100,
  downMbps: 100,
  maxLossUpPct: 0,
  maxLossDownPct: 0,
  frameSize: 1518,
  duration: 60,
};

/** As in internal/twoway/search.go: a result rests on a trial that is at least this long. */
export const CONFIRM_SECONDS = 60;

const SIZE_FIELDS: 'frameSize'[] = ['frameSize'];

interface TwoWayConfigFormProps {
  config: TwoWayConfig;
  setConfig: (config: TwoWayConfig) => void;
  selectedTests: string[];
}

export function TwoWayConfigForm({
  config,
  setConfig,
  selectedTests,
}: TwoWayConfigFormProps): ReactElement | null {
  const form = useConfigForm<TwoWayConfig>({ schema: TwoWayConfigSchema, config, setConfig });
  useTaggedSizes('TwoWay', { form, config, setConfig, fields: SIZE_FIELDS });
  const frameSizeOptions = useFrameSizeOptions(EXTENDED_FRAME_SIZE_OPTIONS);
  const {
    register,
    control: values,
    formState: { errors },
  } = form;
  const { t } = useTranslation(['settings', 'help']);
  const asked = { ...defaultTwoWayConfig, ...useWatch({ control: values }) };
  const link = useTestLink();
  const limit = link === undefined ? undefined : highestFrameMbps(link, asked.frameSize);
  useLoweredDefault(form, 'upMbps', defaultTwoWayConfig.upMbps, limit);
  useLoweredDefault(form, 'downMbps', defaultTwoWayConfig.downMbps, limit);

  if (!hasGroupTests('twoWay', selectedTests)) {
    return null;
  }

  const tooMuch = (rate: number): string | undefined =>
    limit !== undefined && isAbove(rate, limit)
      ? t('linkSpeed.above', { mbps: shownMbps(limit) })
      : undefined;
  const directions = [
    {
      title: t('testConfig.twoWay.toReflector'),
      rate: 'upMbps',
      rateLabel: t('testConfig.twoWay.upMbps'),
      rateHint: t('help:tooltips.testConfig.twoWay.upMbpsHelp'),
      loss: 'maxLossUpPct',
      lossLabel: t('testConfig.twoWay.maxLossUpPct'),
    },
    {
      title: t('testConfig.twoWay.fromReflector'),
      rate: 'downMbps',
      rateLabel: t('testConfig.twoWay.downMbps'),
      rateHint: t('help:tooltips.testConfig.twoWay.downMbpsHelp'),
      loss: 'maxLossDownPct',
      lossLabel: t('testConfig.twoWay.maxLossDownPct'),
    },
  ] as const;

  return (
    <div data-testid="two-way-config-form">
      <div className="stack-lg">
        {directions.map(({ title, rate, rateLabel, rateHint, loss, lossLabel }) => (
          <FormSection key={rate} title={title}>
            <div className="grid gap-default sm:grid-cols-2">
              <div>
                <FormField
                  label={rateLabel}
                  hint={rateHint}
                  error={errors[rate]?.message ?? tooMuch(asked[rate])}
                >
                  {(control) => (
                    <Input
                      {...control}
                      type="number"
                      step="any"
                      {...register(rate, { valueAsNumber: true })}
                    />
                  )}
                </FormField>
                <RateLimit mbps={limit} />
              </div>
              <FormField
                label={lossLabel}
                hint={t('help:tooltips.testConfig.twoWay.maxLossHelp')}
                error={errors[loss]?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step="any"
                    {...register(loss, { valueAsNumber: true })}
                  />
                )}
              </FormField>
            </div>
          </FormSection>
        ))}
        <FormSection title={t('testConfig.twoWay.trials')}>
          <p className="text-sm text-text-muted">
            {t('testConfig.twoWay.atMost')}
            {asked.duration < CONFIRM_SECONDS ? ` ${t('testConfig.twoWay.confirmed')}` : null}
          </p>
          <div className="grid gap-default sm:grid-cols-2">
            <NumberSelectField
              control={values}
              name="frameSize"
              label={t('testConfig.twoWay.frameSize')}
              hint={t('help:tooltips.testConfig.twoWay.frameSizeHelp')}
              error={errors.frameSize?.message}
              options={frameSizeOptions.map((option) => ({
                value: option.value,
                label: t(`testConfig.common.${option.qualifier}`, { size: option.value }),
              }))}
            />
            <FormField
              label={t('testConfig.twoWay.duration')}
              hint={t('help:tooltips.testConfig.twoWay.durationHelp')}
              error={errors.duration?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1}
                  {...register('duration', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>
        </FormSection>
      </div>
    </div>
  );
}
