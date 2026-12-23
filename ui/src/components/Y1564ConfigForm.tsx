/**
 * @fileoverview Stem - Y.1564 Service Activation Test Configuration
 * @description Advanced configuration form for ITU-T Y.1564 / MEF Service Activation Testing.
 *              Allows users to configure service parameters including the CIR and
 *              frame sizes, test duration, and SLA thresholds.
 *
 * Forms-stack pilot (#325): this form is the first to migrate to
 * react-hook-form + valibot. The schema lives at `src/schemas/configs.ts`
 * and is plumbed in via the `useConfigForm` helper. Field-level errors
 * render inline below each input; the cross-field rule (FDV ≤ FD) is
 * shown at the FDV input. The 6 remaining ConfigForms follow the
 * same pattern — see issue #325 for the sweep.
 */

import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { Controller, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import { type FrameMixEntry, frameMixMean, supportsFrameMix } from '../forms/frameMix';
import { EXTENDED_FRAME_SIZE_OPTIONS } from '../forms/frameSizes';
import { useConfigForm } from '../forms/useConfigForm';
import { useLoweredDefault } from '../forms/useLoweredDefault';
import { highestServiceMbps, isAbove, offeredServiceMbps, shownMbps } from '../lib/linkLimits';
import { hasGroupTests } from '../lib/testGroups';
import { Y1564ConfigSchema } from '../schemas/configs';
import { CheckboxField } from './ConfigFormFields';
import { FrameMixEditor, formatFrameMix } from './FrameMixEditor';
import { RateLimit } from './RateLimit';
import { TestSummary } from './TestSummary';

/** Y.1564 service configuration parameters */
export interface Y1564Config {
  /** Committed Information Rate in Mbps */
  cir: number;
  /** Excess Information Rate (Mbps); 0 for none */
  eir: number;
  /** Also check that a policer caps the service */
  policing: boolean;
  /** Frame sizes to test */
  frameSizes: number[];
  /** EMIX service stream measured after the sizes, every size >= 70; undefined for none */
  emix?: FrameMixEntry[];
  /** Configuration test step duration in seconds */
  configStepDuration: number;
  /** Performance test duration in seconds */
  perfTestDuration: number;
  /** Frame Loss Ratio threshold (percentage) */
  flrThreshold: number;
  /** Frame Delay threshold (ms) */
  fdThreshold: number;
  /** Frame Delay Variation threshold (ms) */
  fdvThreshold: number;
}

/** Default Y.1564 configuration */
export const defaultY1564Config: Y1564Config = {
  cir: 100,
  eir: 0,
  policing: false,
  frameSizes: [128, 256, 512, 1024, 1280, 1518],
  configStepDuration: 15,
  perfTestDuration: 900,
  flrThreshold: 0.01,
  fdThreshold: 10,
  fdvThreshold: 5,
};

interface Y1564ConfigFormProps {
  config: Y1564Config;
  setConfig: (config: Y1564Config) => void;
  selectedTests: string[];
}

export function Y1564ConfigForm({
  config,
  setConfig,
  selectedTests,
}: Y1564ConfigFormProps): ReactElement | null {
  const hasY1564Tests = hasGroupTests('y1564', selectedTests);

  const form = useConfigForm<Y1564Config>({
    schema: Y1564ConfigSchema,
    config,
    setConfig,
  });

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
    cir = 0,
    eir = 0,
    policing = false,
    flrThreshold = 0,
    fdThreshold = 0,
    fdvThreshold = 0,
    configStepDuration = 0,
    perfTestDuration = 0,
  } = useWatch({ control });
  const emix = useWatch({ control, name: 'emix' });
  const { t } = useTranslation(['settings', 'help', 'common']);

  const link = useTestLink();
  const limit =
    link === undefined ? undefined : highestServiceMbps(link, { frameSizes, emix }, selectedTests);
  useLoweredDefault(form, 'cir', defaultY1564Config.cir, limit);

  if (!hasY1564Tests) {
    return null;
  }

  const offered = offeredServiceMbps({ cir, eir, policing, frameSizes }, selectedTests);
  const aboveCir = offered > cir;
  let tooMuch: string | undefined;
  if (limit !== undefined && isAbove(offered, limit)) {
    const mbps = shownMbps(limit);
    tooMuch = aboveCir
      ? t('linkSpeed.aboveTotal', { total: shownMbps(offered), mbps })
      : t('linkSpeed.above', { mbps });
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

  const offersAboveCir = selectedTests.some((t) => t === 'y1564_config' || t === 'y1564');
  const isConfigTest = selectedTests.some((t) => t.includes('config'));
  const isPerfTest = selectedTests.some((t) => t.includes('perf'));
  const isFullTest = selectedTests.includes('y1564') || selectedTests.includes('mef');
  // Four at the CIR and below; the MEF tests have none above it.
  const stepsAboveCir = selectedTests.some((t) => t === 'y1564_config' || t === 'y1564')
    ? Number(eir > 0) + Number(policing)
    : 0;

  return (
    <div data-testid="y1564-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.y1564.bandwidth.title')}>
          {/* CIR */}
          <FormField
            label={t('testConfig.y1564.bandwidth.cir')}
            hint={t('help:tooltips.testConfig.y1564.bandwidth.cirHelp')}
            error={errors.cir?.message ?? (aboveCir ? undefined : tooMuch)}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('cir', { valueAsNumber: true })}
              />
            )}
          </FormField>
          <RateLimit mbps={limit} />

          {offersAboveCir ? (
            <>
              <FormField
                label={t('testConfig.y1564.bandwidth.eir')}
                hint={t('help:tooltips.testConfig.y1564.bandwidth.eirHelp')}
                error={errors.eir?.message ?? (aboveCir ? tooMuch : undefined)}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1}
                    {...register('eir', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <CheckboxField
                control={control}
                name="policing"
                label={t('testConfig.y1564.bandwidth.policing')}
                help={t('help:tooltips.testConfig.y1564.bandwidth.policingHelp')}
              />
            </>
          ) : null}
        </FormSection>

        <FormSection title={t('testConfig.y1564.sla.title')}>
          {/* Frame Loss Ratio */}
          <FormField
            label={t('testConfig.y1564.sla.flr')}
            hint={t('help:tooltips.testConfig.y1564.sla.flrHelp')}
            error={errors.flrThreshold?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={0.001}
                {...register('flrThreshold', { valueAsNumber: true })}
              />
            )}
          </FormField>

          {/* Frame Delay */}
          <FormField
            label={t('testConfig.y1564.sla.fd')}
            hint={t('help:tooltips.testConfig.y1564.sla.fdHelp')}
            error={errors.fdThreshold?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('fdThreshold', { valueAsNumber: true })}
              />
            )}
          </FormField>

          {/* Frame Delay Variation */}
          <FormField
            label={t('testConfig.y1564.sla.fdv')}
            hint={t('help:tooltips.testConfig.y1564.sla.fdvHelp')}
            error={errors.fdvThreshold?.message}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                step={1}
                {...register('fdvThreshold', { valueAsNumber: true })}
              />
            )}
          </FormField>
        </FormSection>

        <FormField
          group
          size="lg"
          label={t('testConfig.common.frameSizesTitle')}
          hint={t('help:tooltips.testConfig.y1564.frameSizes.help')}
          error={errors.frameSizes?.message}
        >
          <div className="grid grid-cols-2 gap-compact">
            {EXTENDED_FRAME_SIZE_OPTIONS.map((option) => (
              <Checkbox
                key={option.value}
                checked={frameSizes.includes(option.value)}
                onChange={() => toggleFrameSize(option.value)}
                label={t(`testConfig.common.${option.qualifier}`, { size: option.value })}
              />
            ))}
          </div>
        </FormField>

        {selectedTests.some(supportsFrameMix) ? (
          <Controller
            control={control}
            name="emix"
            render={({ field }) => (
              <FrameMixEditor kind="emix" value={field.value} onChange={field.onChange} />
            )}
          />
        ) : null}

        <FormSection title={t('testConfig.y1564.duration.title')}>
          {isConfigTest || isFullTest ? (
            <>
              <FormField
                label={t('testConfig.y1564.duration.configStep')}
                hint={t('help:tooltips.testConfig.y1564.duration.configStepHelp')}
                error={errors.configStepDuration?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1}
                    {...register('configStepDuration', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <div className="text-xs text-text-muted mt-tight">
                {t('testConfig.y1564.duration.configTotal', {
                  seconds:
                    configStepDuration *
                    (4 + stepsAboveCir) *
                    (frameSizes.length + (emix && selectedTests.some(supportsFrameMix) ? 1 : 0)),
                })}
              </div>
            </>
          ) : null}

          {isPerfTest || isFullTest ? (
            <>
              <FormField
                label={t('testConfig.y1564.duration.perf')}
                hint={t('help:tooltips.testConfig.y1564.duration.perfHelp')}
                error={errors.perfTestDuration?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={60}
                    {...register('perfTestDuration', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <div className="text-xs text-text-muted mt-tight">
                {t('testConfig.y1564.duration.perfMinutes', {
                  minutes: Math.floor(perfTestDuration / 60),
                })}
              </div>
            </>
          ) : null}
        </FormSection>

        {/* Cross-field error footer */}
        <TestSummary>
          <div>{t('testConfig.y1564.summary.service', { cir })}</div>
          {frameSizes.length > 0 ? (
            <div>{t('testConfig.common.frameSizesSummary', { sizes: frameSizes.join(', ') })}</div>
          ) : null}
          {emix && selectedTests.some(supportsFrameMix) ? (
            <div data-testid="emix-summary">
              {t('testConfig.frameMix.summary', {
                mix: formatFrameMix(emix),
                mean: frameMixMean(emix).toFixed(2),
              })}
            </div>
          ) : null}
          <div>
            {t('testConfig.y1564.summary.sla', {
              flr: flrThreshold,
              fd: fdThreshold,
              fdv: fdvThreshold,
            })}
          </div>
        </TestSummary>
      </div>
    </div>
  );
}

export default Y1564ConfigForm;
