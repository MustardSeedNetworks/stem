/**
 * @fileoverview Stem - UDP Probe Configuration
 * @description Migrated to react-hook-form + valibot per #325.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import type { FrameSizeOption } from '../forms/frameSizes';
import { useFrameSizeOptions, useTaggedSizes } from '../forms/taggedSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { carriedMbps, isAbove, probeMbps, shownMbps } from '../lib/linkLimits';
import { hasGroupTests } from '../lib/testGroups';
import { ProbeConfigSchema } from '../schemas/configs';
import { NumberSelectField } from './ConfigFormFields';
import { TestSummary } from './TestSummary';

/** UDP probe configuration parameters */
export interface ProbeConfig {
  /** Frame size in bytes */
  frameSize: number;
  /** Frames to send */
  count: number;
  /** Milliseconds between frames */
  intervalMs: number;
}

/** Default UDP probe configuration */
export const defaultProbeConfig: ProbeConfig = {
  frameSize: 128,
  count: 10,
  intervalMs: 100,
};

/**
 * Probe frames are deliberately a subset of the sweep sizes: no
 * 1280, no jumbo, and no 64 — the extended payload does not fit one
 * (MIN_EXTENDED_FRAME_SIZE). Kept local rather than filtered out of the shared
 * list, so the set is stated rather than inferred from an exclusion.
 */
export const PROBE_FRAME_SIZE_OPTIONS: FrameSizeOption[] = [
  { value: 128, qualifier: 'frameSizeMin' },
  { value: 256, qualifier: 'frameSize' },
  { value: 512, qualifier: 'frameSize' },
  { value: 1024, qualifier: 'frameSize' },
  { value: 1518, qualifier: 'frameSizeMax' },
];

const SIZE_FIELDS: 'frameSize'[] = ['frameSize'];

interface ProbeConfigFormProps {
  config: ProbeConfig;
  setConfig: (config: ProbeConfig) => void;
  selectedTests: string[];
}

export function ProbeConfigForm({
  config,
  setConfig,
  selectedTests,
}: ProbeConfigFormProps): ReactElement | null {
  const hasProbeTests = hasGroupTests('probe', selectedTests);

  const form = useConfigForm<ProbeConfig>({
    schema: ProbeConfigSchema,
    config,
    setConfig,
  });
  useTaggedSizes('Probe', { form, config, setConfig, fields: SIZE_FIELDS });
  const frameSizeOptions = useFrameSizeOptions(PROBE_FRAME_SIZE_OPTIONS);
  const {
    register,
    control,
    formState: { errors },
  } = form;

  // The React Compiler memoizes a render-time watch(), so the form would keep
  // drawing the values it first rendered; useWatch subscribes properly.
  const { frameSize, intervalMs, count } = {
    ...defaultProbeConfig,
    ...useWatch({ control }),
  };
  const { t } = useTranslation(['settings', 'help']);

  const link = useTestLink();
  const limit = link === undefined ? undefined : carriedMbps(link, frameSize);
  const load = probeMbps(frameSize, intervalMs);
  const tooMuch =
    limit !== undefined && isAbove(load, limit)
      ? t('linkSpeed.probeAbove', { total: load.toFixed(2), mbps: shownMbps(limit) })
      : undefined;

  if (!hasProbeTests) {
    return null;
  }

  return (
    <div data-testid="probe-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.probe.measurement.title')}>
          <div className="grid gap-default sm:grid-cols-2">
            <NumberSelectField
              control={control}
              name="frameSize"
              label={t('testConfig.probe.measurement.frameSize')}
              hint={t('help:tooltips.testConfig.probe.measurement.frameSizeHelp')}
              error={errors.frameSize?.message}
              options={frameSizeOptions.map((option) => ({
                value: option.value,
                label: t(`testConfig.common.${option.qualifier}`, { size: option.value }),
              }))}
            />

            <FormField
              label={t('testConfig.probe.measurement.interval')}
              hint={t('help:tooltips.testConfig.probe.measurement.intervalHelp')}
              error={errors.intervalMs?.message ?? tooMuch}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={10}
                  {...register('intervalMs', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>

          <div className="grid gap-default sm:grid-cols-2">
            <FormField
              label={t('testConfig.probe.measurement.count')}
              hint={t('help:tooltips.testConfig.probe.measurement.countHelp')}
              error={errors.count?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1}
                  {...register('count', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>
        </FormSection>

        <TestSummary>
          <div>
            {t('testConfig.probe.summary.frame', {
              size: frameSize,
              interval: intervalMs,
              count,
            })}
          </div>
        </TestSummary>
      </div>
    </div>
  );
}

export default ProbeConfigForm;
