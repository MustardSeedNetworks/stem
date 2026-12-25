/**
 * @fileoverview Stem - RFC 2889 LAN Switch Test Configuration
 * @description Configuration form for RFC 2889 LAN Switch Benchmarking Tests.
 *              Migrated to react-hook-form + valibot per #325.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import type { FrameSizeOption } from '../forms/frameSizes';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { hasGroupTests } from '../lib/testGroups';
import { RFC2889ConfigSchema } from '../schemas/configs';
import { NumberSelectField } from './ConfigFormFields';
import { TestSummary } from './TestSummary';

/** RFC 2889 test configuration parameters */
export interface RFC2889Config {
  /** Frame size in bytes */
  frameSize: number;
  /** Test duration in seconds */
  duration: number;
  /** Warmup duration before measurement (seconds) */
  warmup: number;
  /** Maximum acceptable frame loss (percentage) */
  acceptableLoss: number;
}

/** Default RFC 2889 configuration */
export const defaultRFC2889Config: RFC2889Config = {
  frameSize: 64,
  duration: 60,
  warmup: 2,
  acceptableLoss: 0.0,
};

/** Switch benchmarking stops at the standard MTU; no jumbo. */
const FRAME_SIZE_OPTIONS: FrameSizeOption[] = [
  { value: 64, qualifier: 'frameSizeMin' },
  { value: 128, qualifier: 'frameSize' },
  { value: 256, qualifier: 'frameSize' },
  { value: 512, qualifier: 'frameSize' },
  { value: 1024, qualifier: 'frameSize' },
  { value: 1280, qualifier: 'frameSize' },
  { value: 1518, qualifier: 'frameSizeMax' },
];

const SIZE_FIELDS: 'frameSize'[] = ['frameSize'];

interface RFC2889ConfigFormProps {
  config: RFC2889Config;
  setConfig: (config: RFC2889Config) => void;
  selectedTests: string[];
}

export function RFC2889ConfigForm({
  config,
  setConfig,
  selectedTests,
}: RFC2889ConfigFormProps): ReactElement | null {
  const hasRFC2889Tests = hasGroupTests('rfc2889', selectedTests);

  const form = useConfigForm<RFC2889Config>({
    schema: RFC2889ConfigSchema,
    config,
    setConfig,
  });
  useTaggedSizes('RFC2889', { form, config, setConfig, fields: SIZE_FIELDS });
  const frameSizeOptions = useFrameSizeOptions(FRAME_SIZE_OPTIONS);
  const {
    register,
    control,
    formState: { errors },
  } = form;

  // The React Compiler memoizes a render-time watch(), so the form would keep
  // drawing the values it first rendered; useWatch subscribes properly.
  const { frameSize, duration, warmup } = {
    ...defaultRFC2889Config,
    ...useWatch({ control }),
  };
  const { t } = useTranslation(['settings', 'help']);

  if (!hasRFC2889Tests) {
    return null;
  }

  return (
    <div data-testid="rfc2889-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.rfc2889.params.title')}>
          <div className="grid gap-default sm:grid-cols-2">
            <FormField
              label={t('testConfig.rfc2889.params.duration')}
              hint={t('help:tooltips.testConfig.rfc2889.params.durationHelp')}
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
              label={t('testConfig.rfc2889.params.warmup')}
              hint={t('help:tooltips.testConfig.rfc2889.params.warmupHelp')}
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

        <NumberSelectField
          control={control}
          name="frameSize"
          label={t('testConfig.rfc2889.params.frameSize')}
          hint={t('help:tooltips.testConfig.rfc2889.params.frameSizeHelp')}
          error={errors.frameSize?.message}
          options={frameSizeOptions.map((option) => ({
            value: option.value,
            label: t(`testConfig.common.${option.qualifier}`, { size: option.value }),
          }))}
        />

        <FormSection title={t('testConfig.rfc2889.switch.title')}>
          <FormField
            label={t('testConfig.rfc2889.switch.loss')}
            hint={t('help:tooltips.testConfig.rfc2889.switch.lossHelp')}
            error={errors.acceptableLoss?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={0.001}
                {...register('acceptableLoss', { valueAsNumber: true })}
              />
            )}
          </FormField>
        </FormSection>

        <TestSummary>
          <div>
            {t('testConfig.common.selectedTests')}:{' '}
            {[
              selectedTests.includes('rfc2889_forwarding') &&
                t('testConfig.rfc2889.tests.forwarding'),
              selectedTests.includes('rfc2889_broadcast') &&
                t('testConfig.rfc2889.tests.broadcast'),
            ]
              .filter(Boolean)
              .join(', ')}
          </div>
          <div>{t('testConfig.rfc2889.summary.frameSize', { size: frameSize })}</div>
          <div>{t('testConfig.rfc2889.summary.duration', { duration, warmup })}</div>
        </TestSummary>
      </div>
    </div>
  );
}

export default RFC2889ConfigForm;
