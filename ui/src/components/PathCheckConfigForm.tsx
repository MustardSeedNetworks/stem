/**
 * @fileoverview Stem - UDP Path Check Configuration
 * @description Configuration form for the UDP path checks.
 *              Migrated to react-hook-form + valibot per #325; the
 *              cross-field rule (minRTT ≤ maxRTT) is enforced by the
 *              schema and shown at the minimum RTT input.
 */

import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { FormSection } from '@mustardseednetworks/ui-shared/FormSection';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ReactElement } from 'react';
import { useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useTestLink } from '../contexts/LinkSpeedContext';
import { anyUses } from '../forms/testSettings';
import { useConfigForm } from '../forms/useConfigForm';
import { useLoweredDefault } from '../forms/useLoweredDefault';
import { highestSegmentMbps, isAbove, shownMbps } from '../lib/linkLimits';
import { testsInGroups } from '../lib/testGroups';
import { PathCheckConfigSchema } from '../schemas/configs';
import { useIsTagged } from '../stores/vlan-store';
import { NumberSelectField } from './ConfigFormFields';
import { RateLimit } from './RateLimit';
import { TestSummary } from './TestSummary';

/** Path check configuration parameters */
export interface PathCheckConfig {
  targetRateMbps: number;
  minRTTMs: number;
  maxRTTMs: number;
  rwndSize: number;
  duration: number;
  parallelStreams: number;
  mss: number;
}

/** Default path check configuration */
export const defaultPathCheckConfig: PathCheckConfig = {
  targetRateMbps: 100,
  minRTTMs: 0,
  maxRTTMs: 100,
  rwndSize: 65535,
  duration: 30,
  parallelStreams: 1,
  mss: 1460,
};

/** Segment sizes, with the qualifier as a key so only the qualifier moves. */
const MSS_OPTIONS: Array<{ value: number; key: string }> = [
  { value: 536, key: 'mssMin' },
  { value: 1220, key: 'mssReduced' },
  { value: 1460, key: 'mssStandard' },
  { value: 8960, key: 'mssJumbo' },
];

function formatBDP(bdpBytes: number): string {
  if (bdpBytes >= 1048576) {
    return `${(bdpBytes / 1048576).toFixed(2)} MB`;
  }
  if (bdpBytes >= 1024) {
    return `${(bdpBytes / 1024).toFixed(2)} KB`;
  }
  return `${bdpBytes.toFixed(0)} B`;
}

interface PathCheckConfigFormProps {
  config: PathCheckConfig;
  setConfig: (config: PathCheckConfig) => void;
  selectedTests: string[];
}

export function PathCheckConfigForm({
  config,
  setConfig,
  selectedTests,
}: PathCheckConfigFormProps): ReactElement | null {
  const tests = testsInGroups(['pathCheck'], selectedTests);

  const form = useConfigForm<PathCheckConfig>({
    schema: PathCheckConfigSchema,
    config,
    setConfig,
    selectedTests: tests,
  });
  const {
    register,
    control,
    formState: { errors },
  } = form;

  // The React Compiler memoizes a render-time watch(), so the form would keep
  // drawing the values it first rendered; useWatch subscribes properly.
  const { targetRateMbps, minRTTMs, maxRTTMs, rwndSize, duration, parallelStreams, mss } = {
    ...defaultPathCheckConfig,
    ...useWatch({ control }),
  };
  const { t } = useTranslation(['settings', 'help']);

  const link = useTestLink();
  const tagged = useIsTagged();
  const limit = link === undefined ? undefined : highestSegmentMbps(link, mss, tagged);
  useLoweredDefault(form, 'targetRateMbps', defaultPathCheckConfig.targetRateMbps, limit);

  if (tests.length === 0) {
    return null;
  }

  const tooMuch =
    limit !== undefined && isAbove(targetRateMbps, limit)
      ? t('linkSpeed.above', { mbps: shownMbps(limit) })
      : undefined;

  const uses = (setting: keyof PathCheckConfig): boolean => anyUses(tests, setting);

  const bdp = (targetRateMbps * 1000000 * maxRTTMs) / 8000;
  const bdpFormatted = formatBDP(bdp);

  return (
    <div data-testid="pathcheck-config-form">
      <div className="stack-lg">
        <FormSection title={t('testConfig.pathCheck.network.title')}>
          <div className="grid gap-default sm:grid-cols-3">
            <div>
              <FormField
                label={t('testConfig.pathCheck.network.targetRate')}
                hint={t('help:tooltips.testConfig.pathCheck.network.targetRateHelp')}
                error={errors.targetRateMbps?.message ?? tooMuch}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1}
                    {...register('targetRateMbps', { valueAsNumber: true })}
                  />
                )}
              </FormField>
              <RateLimit mbps={limit} />
            </div>

            <FormField
              label={t('testConfig.pathCheck.network.minRtt')}
              hint={t('help:tooltips.testConfig.pathCheck.network.minRttHelp')}
              error={errors.minRTTMs?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={0.1}
                  {...register('minRTTMs', { valueAsNumber: true })}
                />
              )}
            </FormField>

            <FormField
              label={t('testConfig.pathCheck.network.maxRtt')}
              hint={t('help:tooltips.testConfig.pathCheck.network.maxRttHelp')}
              error={errors.maxRTTMs?.message}
            >
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  step={0.1}
                  {...register('maxRTTMs', { valueAsNumber: true })}
                />
              )}
            </FormField>
          </div>
        </FormSection>

        <FormSection title={t('testConfig.pathCheck.tcp.title')}>
          <div className="grid gap-default sm:grid-cols-2">
            {uses('rwndSize') ? (
              <FormField
                label={t('testConfig.pathCheck.tcp.rwnd')}
                hint={t('help:tooltips.testConfig.pathCheck.tcp.rwndHelp')}
                error={errors.rwndSize?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1024}
                    {...register('rwndSize', { valueAsNumber: true })}
                  />
                )}
              </FormField>
            ) : null}

            <NumberSelectField
              control={control}
              name="mss"
              label={t('testConfig.pathCheck.tcp.mss')}
              hint={t('help:tooltips.testConfig.pathCheck.tcp.mssHelp')}
              error={errors.mss?.message}
              options={MSS_OPTIONS.map((option) => ({
                value: option.value,
                label: t(`testConfig.pathCheck.tcp.${option.key}` as never, { size: option.value }),
              }))}
            />
          </div>

          {uses('parallelStreams') ? (
            <div className="grid gap-default sm:grid-cols-2">
              <FormField
                label={t('testConfig.pathCheck.tcp.streams')}
                hint={t('help:tooltips.testConfig.pathCheck.tcp.streamsHelp')}
                error={errors.parallelStreams?.message}
              >
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    step={1}
                    {...register('parallelStreams', { valueAsNumber: true })}
                  />
                )}
              </FormField>
            </div>
          ) : null}
        </FormSection>

        {uses('duration') ? (
          <FormField
            label={t('testConfig.pathCheck.tcp.duration')}
            hint={t('help:tooltips.testConfig.pathCheck.tcp.durationHelp')}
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

        <TestSummary>
          <div>
            {t('testConfig.common.selectedTests')}:{' '}
            {[
              tests.includes('pathcheck_throughput') && t('testConfig.pathCheck.tests.throughput'),
              tests.includes('pathcheck_rtt') && t('testConfig.pathCheck.tests.rtt'),
            ]
              .filter(Boolean)
              .join(', ')}
          </div>
          <div>{t('testConfig.pathCheck.summary.target', { rate: targetRateMbps })}</div>
          <div>{t('testConfig.pathCheck.summary.rtt', { min: minRTTMs, max: maxRTTMs })}</div>
          <div>
            {t('testConfig.pathCheck.summary.bdp', { bdp: bdpFormatted })}
            {uses('rwndSize') && rwndSize * parallelStreams < bdp ? (
              <span className="text-status-warning ml-inline">
                {t('testConfig.pathCheck.summary.rwndBelowBdp')}
              </span>
            ) : null}
          </div>
          {uses('parallelStreams') ? (
            <div>{t('testConfig.pathCheck.summary.streams', { streams: parallelStreams })}</div>
          ) : null}
          {uses('duration') ? (
            <div>{t('testConfig.pathCheck.summary.duration', { duration })}</div>
          ) : null}
        </TestSummary>
      </div>
    </div>
  );
}

export default PathCheckConfigForm;
