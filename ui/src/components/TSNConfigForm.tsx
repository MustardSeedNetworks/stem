/**
 * @fileoverview Stem - TSN Test Configuration
 * @description Migrated to react-hook-form + valibot per #325. Uses
 *              FormProvider/useFormContext so the sub-component
 *              decomposition (test params / limits / summary) doesn't
 *              have to thread the form instance through props.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { FormProvider, useFormContext, useFormState, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import type { FrameSizeOption } from '../forms/frameSizes';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { hasGroupTests } from '../lib/testGroups';
import { TSNConfigSchema } from '../schemas/configs';
import { NumberSelectField } from './ConfigFormFields';
import { TestSummary } from './TestSummary';

/** TSN test configuration parameters */
export interface TSNConfig {
  duration: number;
  warmup: number;
  frameSize: number;
  maxLatencyNs: number;
  maxMeanDeviationNs: number;
  maxLossPct: number;
}

/** Default TSN configuration */
export const defaultTSNConfig: TSNConfig = {
  duration: 60,
  warmup: 5,
  frameSize: 128,
  maxLatencyNs: 1000000,
  maxMeanDeviationNs: 100000,
  maxLossPct: 0,
};

/**
 * TSN measures bounded latency at standard sizes; no jumbo, and no 64 — the
 * extended payload does not fit one (MIN_EXTENDED_FRAME_SIZE).
 */
const FRAME_SIZE_OPTIONS: FrameSizeOption[] = [
  { value: 128, qualifier: 'frameSizeMin' },
  { value: 256, qualifier: 'frameSize' },
  { value: 512, qualifier: 'frameSize' },
  { value: 1024, qualifier: 'frameSize' },
  { value: 1518, qualifier: 'frameSizeMax' },
];

function formatNs(ns: number): string {
  if (ns >= 1000000000) return `${(ns / 1000000000).toFixed(1)} s`;
  if (ns >= 1000000) return `${(ns / 1000000).toFixed(1)} ms`;
  if (ns >= 1000) return `${(ns / 1000).toFixed(1)} us`;
  return `${ns} ns`;
}

function TestParametersSection(): ReactElement {
  const { register, control } = useFormContext<TSNConfig>();
  // formState off the shared form object is current only when the form's owner
  // re-renders; useFormState subscribes this section, as useWatch does.
  const { errors } = useFormState({ control });
  const { t } = useTranslation(['settings', 'help']);
  const frameSizeOptions = useFrameSizeOptions(FRAME_SIZE_OPTIONS);
  return (
    <FormSection title={t('testConfig.tsn.params.title')}>
      <div className="grid gap-default sm:grid-cols-3">
        <FormField
          label={t('testConfig.tsn.params.duration')}
          hint={t('help:tooltips.testConfig.tsn.params.durationHelp')}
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
          label={t('testConfig.tsn.params.warmup')}
          hint={t('help:tooltips.testConfig.tsn.params.warmupHelp')}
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
        <NumberSelectField
          control={control}
          name="frameSize"
          label={t('testConfig.tsn.params.frameSize')}
          hint={t('help:tooltips.testConfig.tsn.params.frameSizeHelp')}
          error={errors.frameSize?.message}
          options={frameSizeOptions.map((option) => ({
            value: option.value,
            label: t(`testConfig.common.${option.qualifier}`, { size: option.value }),
          }))}
        />
      </div>
    </FormSection>
  );
}

function TimingRequirementsSection(): ReactElement {
  const { register, control } = useFormContext<TSNConfig>();
  const { errors } = useFormState({ control });
  const { t } = useTranslation(['settings', 'help']);
  return (
    <FormSection title={t('testConfig.tsn.timing.title')}>
      <div className="grid gap-default sm:grid-cols-3">
        <FormField
          label={t('testConfig.tsn.timing.maxLatency')}
          hint={t('help:tooltips.testConfig.tsn.timing.maxLatencyHelp')}
          error={errors.maxLatencyNs?.message}
        >
          {(control) => (
            <Input
              {...control}
              type="number"
              step={1000}
              {...register('maxLatencyNs', { valueAsNumber: true })}
            />
          )}
        </FormField>
        <FormField
          label={t('testConfig.tsn.timing.maxMeanDeviation')}
          hint={t('help:tooltips.testConfig.tsn.timing.maxMeanDeviationHelp')}
          error={errors.maxMeanDeviationNs?.message}
        >
          {(control) => (
            <Input
              {...control}
              type="number"
              step={1000}
              {...register('maxMeanDeviationNs', { valueAsNumber: true })}
            />
          )}
        </FormField>
        <FormField
          label={t('testConfig.tsn.timing.maxLoss')}
          hint={t('help:tooltips.testConfig.tsn.timing.maxLossHelp')}
          error={errors.maxLossPct?.message}
        >
          {(control) => (
            <Input
              {...control}
              type="number"
              step={0.001}
              {...register('maxLossPct', { valueAsNumber: true })}
            />
          )}
        </FormField>
      </div>
    </FormSection>
  );
}

function TestSummarySection(): ReactElement {
  const { control } = useFormContext<TSNConfig>();
  const { t } = useTranslation(['settings', 'help']);
  const v = { ...defaultTSNConfig, ...useWatch({ control }) };
  return (
    <TestSummary>
      <div>
        {t('testConfig.common.selectedTests')}: {t('testConfig.tsn.tests.latency')}
      </div>
      <div>{t('testConfig.tsn.summary.frameSize', { size: v.frameSize })}</div>
      <div>
        {t('testConfig.tsn.summary.timing', {
          latency: formatNs(v.maxLatencyNs),
          meanDeviation: formatNs(v.maxMeanDeviationNs),
          loss: v.maxLossPct,
        })}
      </div>
      <div>{t('testConfig.tsn.summary.duration', { duration: v.duration, warmup: v.warmup })}</div>
    </TestSummary>
  );
}

const SIZE_FIELDS: 'frameSize'[] = ['frameSize'];

interface TSNConfigFormProps {
  config: TSNConfig;
  setConfig: (config: TSNConfig) => void;
  selectedTests: string[];
}

export function TSNConfigForm({
  config,
  setConfig,
  selectedTests,
}: TSNConfigFormProps): ReactElement | null {
  const hasTSNTests = hasGroupTests('tsn', selectedTests);

  const form = useConfigForm<TSNConfig>({
    schema: TSNConfigSchema,
    config,
    setConfig,
  });
  useTaggedSizes('TSN', { form, config, setConfig, fields: SIZE_FIELDS });

  if (!hasTSNTests) {
    return null;
  }

  return (
    <div data-testid="tsn-config-form">
      <FormProvider {...form}>
        <div className="stack-lg">
          <TestParametersSection />
          <TimingRequirementsSection />
          <TestSummarySection />
        </div>
      </FormProvider>
    </div>
  );
}

export default TSNConfigForm;
