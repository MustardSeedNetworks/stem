/**
 * @fileoverview Stem - RFC 2544 Benchmark Test Configuration
 * @description Advanced configuration form for RFC 2544 Benchmarking Tests.
 *              Migrated to react-hook-form + valibot per #325. The schema
 *              lives at src/schemas/configs.ts (RFC2544ConfigSchema).
 */

import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { Controller, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { type FrameMixEntry, frameMixMean, supportsFrameMix } from '../forms/frameMix';
import { FRAME_SIZE_OPTIONS } from '../forms/frameSizes';
import { rfc2544Seconds } from '../forms/rfc2544Estimate';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { anyUses } from '../forms/testSettings';
import { useConfigForm } from '../forms/useConfigForm';
import { testsInGroups } from '../lib/testGroups';
import { RFC2544ConfigSchema } from '../schemas/configs';
import { FrameMixEditor, formatFrameMix } from './FrameMixEditor';
import { TestSummary } from './TestSummary';

/** RFC 2544 test configuration parameters */
export interface RFC2544Config {
  /** Test duration in seconds */
  duration: number;
  /** Frame sizes to test (bytes) */
  frameSizes: number[];
  /** IMIX stream measured after the sizes by throughput and latency; undefined for none */
  imix?: FrameMixEntry[];
  /** Resolution for binary search (percentage) */
  resolution: number;
  /** Maximum acceptable frame loss (percentage) */
  maxLoss: number;
  /** Warmup duration before measurement (seconds) */
  warmup: number;
  /** Number of trials per test point */
  trials: number;
  /** Step size for frame loss rate test (percentage) */
  stepSize: number;
}

/** Default RFC 2544 configuration */
export const defaultRFC2544Config: RFC2544Config = {
  duration: 60,
  frameSizes: [64, 128, 256, 512, 1024, 1280, 1518],
  resolution: 0.1,
  maxLoss: 0.0,
  warmup: 2,
  trials: 3,
  stepSize: 10,
};

/** Load levels the frame loss sweep runs: 100% down to 10% of line rate. */
function frameLossLevels(stepSize: number): number {
  return stepSize > 0 ? Math.floor(90 / stepSize + 1e-6) + 1 : 0;
}

const SIZE_FIELDS: ('frameSizes' | 'imix')[] = ['frameSizes', 'imix'];

interface RFC2544ConfigFormProps {
  config: RFC2544Config;
  setConfig: (config: RFC2544Config) => void;
  selectedTests: string[];
}

export function RFC2544ConfigForm({
  config,
  setConfig,
  selectedTests,
}: RFC2544ConfigFormProps): ReactElement | null {
  const { t } = useTranslation(['settings', 'help', 'common']);
  const tests = testsInGroups(['rfc2544'], selectedTests);

  const form = useConfigForm<RFC2544Config>({
    schema: RFC2544ConfigSchema,
    config,
    setConfig,
    selectedTests: tests,
  });
  useTaggedSizes('RFC2544', { form, config, setConfig, fields: SIZE_FIELDS });
  const frameSizeOptions = useFrameSizeOptions(FRAME_SIZE_OPTIONS);
  const {
    register,
    control,
    setValue,
    formState: { errors },
  } = form;

  // The React Compiler memoizes a render-time watch(), so the form would keep
  // drawing the values it first rendered; useWatch subscribes properly.
  const {
    frameSizes = [],
    duration = 0,
    warmup = 0,
    trials = 0,
    resolution = 0,
    maxLoss = 0,
    stepSize = 0,
  } = useWatch({ control });
  const imix = useWatch({ control, name: 'imix' });

  if (tests.length === 0) {
    return null;
  }

  const toggleFrameSize = (size: number): void => {
    if (frameSizes.includes(size)) {
      setValue(
        'frameSizes',
        frameSizes.filter((s) => s !== size),
        { shouldValidate: true, shouldDirty: true },
      );
    } else {
      setValue(
        'frameSizes',
        [...frameSizes, size].sort((a, b) => a - b),
        {
          shouldValidate: true,
          shouldDirty: true,
        },
      );
    }
  };

  const uses = (setting: keyof RFC2544Config): boolean => anyUses(tests, setting);
  const mixRuns = imix ? tests.filter(supportsFrameMix).length : 0;

  const settings = { duration, warmup, trials, resolution, stepSize };
  const estimatedSeconds = tests.reduce((sum, id) => {
    const runs = frameSizes.length + (imix && supportsFrameMix(id) ? 1 : 0);
    return sum + rfc2544Seconds(id, settings) * runs;
  }, 0);

  return (
    <div data-testid="rfc2544-config-form" className="stack-lg">
      <FormSection title={t('testConfig.rfc2544.duration.title')}>
        {uses('duration') ? (
          <FormField
            label={t('testConfig.rfc2544.duration.perTest')}
            hint={t('help:tooltips.testConfig.rfc2544.duration.perTestHelp')}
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
        ) : null}

        {uses('warmup') ? (
          <FormField
            label={t('testConfig.rfc2544.duration.warmup')}
            hint={t('help:tooltips.testConfig.rfc2544.duration.warmupHelp')}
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
        ) : null}

        {uses('trials') ? (
          <FormField
            label={t('testConfig.rfc2544.duration.trials')}
            hint={t('help:tooltips.testConfig.rfc2544.duration.trialsHelp')}
            error={errors.trials?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('trials', { valueAsNumber: true })}
              />
            )}
          </FormField>
        ) : null}
      </FormSection>

      {uses('resolution') ? (
        <FormSection title={t('testConfig.rfc2544.throughput.title')}>
          <FormField
            label={t('testConfig.rfc2544.throughput.resolution')}
            hint={t('help:tooltips.testConfig.rfc2544.throughput.resolutionHelp')}
            error={errors.resolution?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={0.01}
                {...register('resolution', { valueAsNumber: true })}
              />
            )}
          </FormField>

          <FormField
            label={t('testConfig.rfc2544.throughput.maxLoss')}
            hint={t('help:tooltips.testConfig.rfc2544.throughput.maxLossHelp')}
            error={errors.maxLoss?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={0.001}
                {...register('maxLoss', { valueAsNumber: true })}
              />
            )}
          </FormField>
        </FormSection>
      ) : null}

      {uses('stepSize') ? (
        <FormSection title={t('testConfig.rfc2544.frameLoss.title')}>
          <FormField
            label={t('testConfig.rfc2544.frameLoss.stepSize')}
            hint={t('help:tooltips.testConfig.rfc2544.frameLoss.stepSizeHelp')}
            error={errors.stepSize?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('stepSize', { valueAsNumber: true })}
              />
            )}
          </FormField>
          <div className="text-xs text-text-muted mt-tight">
            {t('testConfig.rfc2544.frameLoss.testsAt', { levels: frameLossLevels(stepSize) })}
          </div>
        </FormSection>
      ) : null}

      <FormField
        group
        size="lg"
        label={t('testConfig.common.frameSizesTitle')}
        hint={t('help:tooltips.testConfig.rfc2544.frameSizes.help')}
        error={errors.frameSizes?.message}
      >
        <div className="grid grid-cols-2 gap-compact">
          {frameSizeOptions.map((option) => (
            <Checkbox
              key={option.value}
              data-testid={`rfc2544-frame-size-${option.value}`}
              checked={frameSizes.includes(option.value)}
              onChange={() => toggleFrameSize(option.value)}
              label={t(`testConfig.common.${option.qualifier}`, { size: option.value })}
            />
          ))}
        </div>
      </FormField>

      {uses('imix') ? (
        <Controller
          control={control}
          name="imix"
          render={({ field }) => (
            <FrameMixEditor kind="imix" value={field.value} onChange={field.onChange} />
          )}
        />
      ) : null}

      <TestSummary>
        <div>
          {t('testConfig.common.selectedTests')}:{' '}
          {[
            tests.includes('rfc2544_throughput') && t('testConfig.rfc2544.tests.throughput'),
            tests.includes('rfc2544_latency') && t('testConfig.rfc2544.tests.latency'),
            tests.includes('rfc2544_frame_loss') && t('testConfig.rfc2544.tests.frameLoss'),
            tests.includes('rfc2544_back_to_back') && t('testConfig.rfc2544.tests.backToBack'),
            tests.includes('rfc2544_system_recovery') &&
              t('testConfig.rfc2544.tests.systemRecovery'),
            tests.includes('rfc2544_reset') && t('testConfig.rfc2544.tests.reset'),
          ]
            .filter(Boolean)
            .join(', ')}
        </div>
        {frameSizes.length > 0 ? (
          <div>{t('testConfig.common.frameSizesSummary', { sizes: frameSizes.join(', ') })}</div>
        ) : null}
        {imix && mixRuns > 0 ? (
          <div data-testid="imix-summary">
            {t('testConfig.frameMix.summary', {
              mix: formatFrameMix(imix),
              mean: frameMixMean(imix).toFixed(2),
            })}
          </div>
        ) : null}
        {uses('duration') ? (
          <div>
            {uses('warmup') && warmup > 0
              ? t('testConfig.rfc2544.summary.durationWithWarmup', { duration, warmup })
              : t('testConfig.rfc2544.summary.duration', { duration })}
          </div>
        ) : null}
        {uses('trials') ? <div>{t('testConfig.rfc2544.summary.trials', { trials })}</div> : null}
        {uses('resolution') ? (
          <div>{t('testConfig.rfc2544.summary.throughput', { resolution, maxLoss })}</div>
        ) : null}
        <div className="pt-tight border-t border-surface-border mt-tight">
          {t('testConfig.common.estimatedTime', {
            minutes: Math.ceil(estimatedSeconds / 60),
          })}
        </div>
      </TestSummary>
    </div>
  );
}

export default RFC2544ConfigForm;
