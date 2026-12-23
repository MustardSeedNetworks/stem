/**
 * RFC6349ConfigForm Component
 *
 * Settings and limits of the TCP throughput test. The limits are the operator's:
 * RFC 6349 sets none, and without one a run has no pass or fail.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import { useConfigForm } from '../forms/useConfigForm';
import { carriedMbps, isAbove, shownMbps, TCP_FRAME_SIZE } from '../lib/linkLimits';
import { hasGroupTests } from '../lib/testGroups';
import { RFC6349ConfigSchema } from '../schemas/configs';
import { RateLimit } from './RateLimit';

export interface RFC6349Config {
  bottleneckMbps: number;
  streams: number;
  duration: number;
  windowBytes: number;
  maxTransferTimeRatio: number;
  minEfficiencyPct: number;
  maxBufferDelayPct: number;
}

export const defaultRFC6349Config: RFC6349Config = {
  bottleneckMbps: 0,
  streams: 1,
  duration: 31,
  windowBytes: 0,
  maxTransferTimeRatio: 0,
  minEfficiencyPct: 0,
  maxBufferDelayPct: 0,
};

interface RFC6349ConfigFormProps {
  config: RFC6349Config;
  setConfig: (config: RFC6349Config) => void;
  selectedTests: string[];
}

export function RFC6349ConfigForm({
  config,
  setConfig,
  selectedTests,
}: RFC6349ConfigFormProps): ReactElement | null {
  const {
    register,
    control: values,
    formState: { errors },
  } = useConfigForm<RFC6349Config>({ schema: RFC6349ConfigSchema, config, setConfig });
  const { t } = useTranslation(['settings', 'help']);
  const bottleneckMbps = useWatch({ control: values, name: 'bottleneckMbps' });
  const link = useTestLink();
  const limit = link === undefined ? undefined : carriedMbps(link, TCP_FRAME_SIZE);

  if (!hasGroupTests('rfc6349', selectedTests)) {
    return null;
  }

  const tooMuch =
    limit !== undefined && isAbove(bottleneckMbps, limit)
      ? t('linkSpeed.above', { mbps: shownMbps(limit) })
      : undefined;

  return (
    <div data-testid="rfc6349-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.rfc6349.pathTitle')}>
          <div className="grid gap-default sm:grid-cols-2">
            <div>
              <FormField
                label={t('testConfig.rfc6349.bottleneckMbps')}
                hint={t('help:tooltips.testConfig.rfc6349.bottleneckMbpsHelp')}
                error={errors.bottleneckMbps?.message ?? tooMuch}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1}
                    {...register('bottleneckMbps', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <RateLimit mbps={limit} />
            </div>
            <FormField
              label={t('testConfig.rfc6349.windowBytes')}
              hint={t('help:tooltips.testConfig.rfc6349.windowBytesHelp')}
              error={errors.windowBytes?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1024}
                  {...register('windowBytes', { valueAsNumber: true })}
                />
              )}
            </FormField>
            <FormField
              label={t('testConfig.rfc6349.streams')}
              hint={t('help:tooltips.testConfig.rfc6349.streamsHelp')}
              error={errors.streams?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1}
                  {...register('streams', { valueAsNumber: true })}
                />
              )}
            </FormField>
            <FormField
              label={t('testConfig.rfc6349.duration')}
              hint={t('help:tooltips.testConfig.rfc6349.durationHelp')}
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

        <FormSection title={t('testConfig.rfc6349.limitsTitle')}>
          <p className="text-sm text-text-muted">{t('testConfig.rfc6349.limitsNote')}</p>
          <div className="grid grid-cols-1 gap-default md:grid-cols-3">
            <FormField
              label={t('testConfig.rfc6349.maxTransferTimeRatio')}
              hint={t('help:tooltips.testConfig.rfc6349.maxTransferTimeRatioHelp')}
              error={errors.maxTransferTimeRatio?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={0.1}
                  {...register('maxTransferTimeRatio', { valueAsNumber: true })}
                />
              )}
            </FormField>
            <FormField
              label={t('testConfig.rfc6349.minEfficiencyPct')}
              hint={t('help:tooltips.testConfig.rfc6349.minEfficiencyPctHelp')}
              error={errors.minEfficiencyPct?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={0.1}
                  {...register('minEfficiencyPct', { valueAsNumber: true })}
                />
              )}
            </FormField>
            <FormField
              label={t('testConfig.rfc6349.maxBufferDelayPct')}
              hint={t('help:tooltips.testConfig.rfc6349.maxBufferDelayPctHelp')}
              error={errors.maxBufferDelayPct?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={1}
                  {...register('maxBufferDelayPct', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>
        </FormSection>
      </div>
    </div>
  );
}
