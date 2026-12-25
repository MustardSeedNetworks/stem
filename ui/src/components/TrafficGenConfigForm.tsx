/**
 * @fileoverview Stem - Traffic Generator Configuration
 * @description Migrated to react-hook-form + valibot per #325. Offers only
 *              what the generator applies: no burst, VLAN or MAC settings
 *              (#1744).
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import { FRAME_SIZE_OPTIONS } from '../forms/frameSizes';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { carriedMbps, shownMbps } from '../lib/linkLimits';
import { hasGroupTests } from '../lib/testGroups';
import { TrafficGenConfigSchema } from '../schemas/configs';
import { NumberSelectField } from './ConfigFormFields';
import { TestSummary } from './TestSummary';

/** Traffic generator configuration parameters */
export interface TrafficGenConfig {
  frameSize: number;
  ratePct: number;
  duration: number;
  warmup: number;
  streamId: number;
}

/** Default traffic generator configuration */
export const defaultTrafficGenConfig: TrafficGenConfig = {
  frameSize: 128,
  ratePct: 100,
  duration: 60,
  warmup: 2,
  streamId: 1,
};

// Six presets: past SegmentedControl's five, and too wide for one row on a
// phone, so they are buttons that wrap.
const RATE_PRESETS = [10, 25, 50, 75, 90, 100];

const SIZE_FIELDS: 'frameSize'[] = ['frameSize'];

interface TrafficGenConfigFormProps {
  config: TrafficGenConfig;
  setConfig: (config: TrafficGenConfig) => void;
  selectedTests: string[];
}

export function TrafficGenConfigForm({
  config,
  setConfig,
  selectedTests,
}: TrafficGenConfigFormProps): ReactElement | null {
  const hasTrafficGenTests = hasGroupTests('trafficgen', selectedTests);

  const form = useConfigForm<TrafficGenConfig>({
    schema: TrafficGenConfigSchema,
    config,
    setConfig,
  });
  useTaggedSizes('TrafficGen', { form, config, setConfig, fields: SIZE_FIELDS });
  const frameSizeOptions = useFrameSizeOptions(FRAME_SIZE_OPTIONS);
  const {
    register,
    control,
    setValue,
    formState: { errors },
  } = form;

  // The React Compiler memoizes a render-time watch(), so the form would keep
  // drawing the values it first rendered; useWatch subscribes properly.
  const { frameSize, ratePct, duration, warmup } = {
    ...defaultTrafficGenConfig,
    ...useWatch({ control }),
  };
  const { t } = useTranslation(['settings', 'help']);

  const link = useTestLink();

  if (!hasTrafficGenTests) {
    return null;
  }

  const throughput =
    link === undefined ? undefined : (carriedMbps(link, frameSize) * ratePct) / 100;

  return (
    <div data-testid="trafficgen-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.trafficgen.traffic.title')}>
          <div className="grid grid-cols-1 gap-default sm:grid-cols-2">
            <NumberSelectField
              control={control}
              name="frameSize"
              label={t('testConfig.trafficgen.traffic.frameSize')}
              hint={t('help:tooltips.testConfig.trafficgen.traffic.frameSizeHelp')}
              error={errors.frameSize?.message}
              options={frameSizeOptions.map((option) => ({
                value: option.value,
                label: t(`testConfig.common.${option.qualifier}`, { size: option.value }),
              }))}
            />

            <div>
              <FormField
                label={t('testConfig.trafficgen.traffic.rate')}
                hint={t('help:tooltips.testConfig.trafficgen.traffic.rateHelp')}
                error={errors.ratePct?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={0.01}
                    {...register('ratePct', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <fieldset className="mt-tight flex flex-wrap gap-compact">
                <legend className="sr-only">{t('testConfig.trafficgen.traffic.rate')}</legend>
                {RATE_PRESETS.map((preset) => (
                  <Button
                    key={preset}
                    size="sm"
                    variant={ratePct === preset ? 'primary' : 'secondary'}
                    aria-pressed={ratePct === preset}
                    onClick={() =>
                      setValue('ratePct', preset, { shouldValidate: true, shouldDirty: true })
                    }
                  >
                    {`${preset}%`}
                  </Button>
                ))}
              </fieldset>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-default sm:grid-cols-2">
            <FormField
              label={t('testConfig.trafficgen.traffic.duration')}
              hint={t('help:tooltips.testConfig.trafficgen.traffic.durationHelp')}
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

            <FormField
              label={t('testConfig.trafficgen.traffic.warmup')}
              hint={t('help:tooltips.testConfig.trafficgen.traffic.warmupHelp')}
              error={errors.warmup?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1}
                  {...register('warmup', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>
        </FormSection>

        <FormSection title={t('testConfig.trafficgen.stream.title')}>
          <FormField
            label={t('testConfig.trafficgen.stream.id')}
            hint={t('help:tooltips.testConfig.trafficgen.stream.idHelp')}
            error={errors.streamId?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('streamId', { valueAsNumber: true })}
              />
            )}
          </FormField>
        </FormSection>

        <TestSummary>
          <div>
            {t('testConfig.common.selectedTests')}: {t('testConfig.trafficgen.tests.customStream')}
          </div>
          <div>
            {t('testConfig.trafficgen.summary.frame', {
              size: frameSize,
              rate: ratePct,
              throughput:
                throughput === undefined
                  ? t('linkSpeed.unknownShort')
                  : `${shownMbps(throughput)} Mbps`,
            })}
          </div>
          <div>{t('testConfig.trafficgen.summary.duration', { duration, warmup })}</div>
        </TestSummary>
      </div>
    </div>
  );
}

export default TrafficGenConfigForm;
